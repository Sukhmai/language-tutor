package text

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sukhmai/language-tutor/internal/db"
	analyzerv1 "github.com/sukhmai/language-tutor/internal/gen/analyzer/v1"
	"github.com/sukhmai/language-tutor/internal/jobs"
	"github.com/sukhmai/language-tutor/internal/vocab"
	"github.com/sukhmai/language-tutor/internal/youtube"
)

// Handlers holds the Asynq task handlers for the text pipeline: fetching and
// formatting a YouTube transcript, running local spaCy analysis, and
// backfilling contextual translations. Registered onto an asynq.ServeMux in
// cmd/worker/main.go -- Asynq's server owns retries/backoff/DLQ, so these
// handlers just do the work and return an error (retry) or nil (done).
type Handlers struct {
	pool        *pgxpool.Pool
	queries     *db.Queries
	analyzer    AnalyzerClient
	translator  TranslatorClient
	segmenter   TranscriptSegmenter
	transcriber AudioTranscriber
	youtube     *youtube.Client
	jobsClient  *asynq.Client
}

func NewHandlers(pool *pgxpool.Pool, analyzer AnalyzerClient, translator TranslatorClient, segmenter TranscriptSegmenter, transcriber AudioTranscriber, yt *youtube.Client, jobsClient *asynq.Client) *Handlers {
	return &Handlers{
		pool:        pool,
		queries:     db.New(pool),
		analyzer:    analyzer,
		translator:  translator,
		segmenter:   segmenter,
		transcriber: transcriber,
		youtube:     yt,
		jobsClient:  jobsClient,
	}
}

func unmarshalPayload(t *asynq.Task) (pgtype.UUID, error) {
	id, _, err := unmarshalPayloadWithPosition(t)
	return id, err
}

func unmarshalPayloadWithPosition(t *asynq.Task) (pgtype.UUID, *int32, error) {
	var payload jobs.TextPayload
	if err := json.Unmarshal(t.Payload(), &payload); err != nil {
		return pgtype.UUID{}, nil, fmt.Errorf("unmarshal payload: %w", err)
	}
	var id pgtype.UUID
	if err := id.Scan(payload.TextID); err != nil {
		return pgtype.UUID{}, nil, fmt.Errorf("parse text id %q: %w", payload.TextID, err)
	}
	return id, payload.TokenPosition, nil
}

// HandleFetchTranscript prefers audio transcription when configured, because
// diarization has access to the acoustic speaker-change evidence that caption
// text lacks. Caption download remains the resilient fallback for local
// development and provider/download failures.
func (h *Handlers) HandleFetchTranscript(ctx context.Context, t *asynq.Task) error {
	id, err := unmarshalPayload(t)
	if err != nil {
		return err
	}

	row, err := h.queries.GetTextByID(ctx, id)
	if err != nil {
		return fmt.Errorf("get text %q: %w", id, err)
	}

	videoID, err := youtube.ExtractVideoID(row.Url.String)
	if err != nil {
		// Not retryable -- the URL was already validated at submission
		// time, so this would indicate a bug, not transient flakiness.
		return fmt.Errorf("extract video id from %q: %w", row.Url.String, err)
	}
	if h.transcriber != nil {
		if err := h.fetchDiarizedTranscript(ctx, id, row, videoID); err == nil {
			return nil
		} else {
			slog.Error("text worker: audio transcription failed; falling back to captions", "text_id", row.ID.String(), "video_id", videoID, "err", err)
		}
	}

	transcript, err := h.youtube.FetchTranscript(ctx, videoID, row.Language)
	if err != nil {
		return fmt.Errorf("fetch transcript for %q: %w", id, err)
	}

	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin transcript download tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := h.queries.WithTx(tx)
	if err := qtx.UpdateTextContent(ctx, db.UpdateTextContentParams{
		Content: transcript,
		ID:      id,
	}); err != nil {
		return fmt.Errorf("update raw transcript %q: %w", id, err)
	}
	if err := qtx.MarkTextTranscriptDownloaded(ctx, id); err != nil {
		return fmt.Errorf("mark transcript downloaded %q: %w", id, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit transcript download %q: %w", id, err)
	}

	slog.Info("text worker: transcript downloaded", "text_id", row.ID.String(), "video_id", videoID)

	if err := jobs.Enqueue(ctx, h.jobsClient, jobs.TypeFormatTranscript, row.ID.String(), asynq.MaxRetry(6)); err != nil {
		return fmt.Errorf("enqueue format transcript for %q: %w", id, err)
	}
	return nil
}

func (h *Handlers) fetchDiarizedTranscript(ctx context.Context, id pgtype.UUID, row *db.Text, videoID string) error {
	audio, err := h.youtube.DownloadAudio(ctx, videoID)
	if err != nil {
		return err
	}
	defer audio.Cleanup()
	if err := h.queries.MarkTextAudioDownloaded(ctx, id); err != nil {
		return fmt.Errorf("mark audio downloaded: %w", err)
	}
	slog.Info("text worker: YouTube audio downloaded", "text_id", row.ID.String(), "video_id", videoID, "yt_dlp_path", audio.YtDlpPath, "yt_dlp_version", audio.YtDlpVersion, "player_client", audio.PlayerClient, "site_required_delay", audio.SiteRequiredDelay)

	transcript, err := h.transcriber.Transcribe(ctx, audio.Path, row.Language)
	if err != nil {
		return err
	}

	// Keep the raw turns in content until the dedicated deterministic format
	// stage runs. Speaker labels live only in text_transcript_turns so they
	// are not presented to the linguistic analyzer as vocabulary.
	var content strings.Builder
	for i, turn := range transcript.Turns {
		if i > 0 {
			content.WriteString("\n\n")
		}
		content.WriteString(turn.Text)
	}

	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin diarized transcript tx: %w", err)
	}
	defer tx.Rollback(ctx)
	qtx := h.queries.WithTx(tx)
	if err := qtx.StoreDiarizedTranscript(ctx, db.StoreDiarizedTranscriptParams{
		Content:            content.String(),
		TranscriptProvider: pgtype.Text{String: transcript.Provider, Valid: true},
		TranscriptModel:    pgtype.Text{String: transcript.Model, Valid: true},
		ID:                 id,
	}); err != nil {
		return fmt.Errorf("store diarized transcript: %w", err)
	}
	if err := qtx.DeleteTextTranscriptTurns(ctx, id); err != nil {
		return fmt.Errorf("delete old transcript turns: %w", err)
	}
	for position, turn := range transcript.Turns {
		if err := qtx.InsertTextTranscriptTurn(ctx, db.InsertTextTranscriptTurnParams{
			TextID: id, Position: int32(position), Speaker: int32(turn.Speaker), StartMillis: int32(turn.StartMilli), EndMillis: int32(turn.EndMilli), Confidence: turn.Confidence, Content: turn.Text,
		}); err != nil {
			return fmt.Errorf("store transcript turn %d: %w", position, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit diarized transcript: %w", err)
	}

	slog.Info("text worker: diarized audio transcription complete", "text_id", row.ID.String(), "video_id", videoID, "provider", transcript.Provider, "turns", len(transcript.Turns))
	if err := jobs.Enqueue(ctx, h.jobsClient, jobs.TypeFormatTranscript, row.ID.String(), asynq.MaxRetry(6)); err != nil {
		return fmt.Errorf("enqueue deterministic format for diarized transcript %q: %w", id, err)
	}
	return nil
}

// HandleFormatTranscript reformats the raw YouTube transcript and then hands
// off to analysis. Formatting remains best-effort: if the LLM is unavailable,
// the raw transcript is retained, the phase is marked complete, and analysis
// still proceeds rather than forcing the user to wait for a prettier transcript.
func (h *Handlers) HandleFormatTranscript(ctx context.Context, t *asynq.Task) error {
	id, err := unmarshalPayload(t)
	if err != nil {
		return err
	}

	row, err := h.queries.GetTextByID(ctx, id)
	if err != nil {
		return fmt.Errorf("get text %q: %w", id, err)
	}

	transcript := row.Content
	if row.TranscriptSource.String == "audio_stt" {
		turns, err := h.queries.GetTextTranscriptTurns(ctx, id)
		if err != nil {
			return fmt.Errorf("get diarized transcript turns: %w", err)
		}
		transcript = formatDiarizedTurns(turns)
	} else if formatted, err := h.segmenter.Segment(ctx, row.Content, row.Language); err != nil {
		slog.Error("text worker: transcript formatting failed, continuing with raw transcript", "text_id", row.ID.String(), "err", err)
	} else {
		transcript = formatted
	}

	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin transcript formatting tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := h.queries.WithTx(tx)
	if err := qtx.UpdateTextContent(ctx, db.UpdateTextContentParams{
		Content: transcript,
		ID:      id,
	}); err != nil {
		return fmt.Errorf("update formatted transcript %q: %w", id, err)
	}
	if err := qtx.MarkTextTranscriptFormatted(ctx, id); err != nil {
		return fmt.Errorf("mark transcript formatted %q: %w", id, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit transcript formatting %q: %w", id, err)
	}

	slog.Info("text worker: transcript formatting complete", "text_id", row.ID.String())
	if err := jobs.Enqueue(ctx, h.jobsClient, jobs.TypeAnalyzeText, row.ID.String(), asynq.MaxRetry(6)); err != nil {
		return fmt.Errorf("enqueue analyze for %q: %w", id, err)
	}
	return nil
}

const maxParagraphWords = 90
const maxParagraphSentences = 4

// formatDiarizedTurns adds only paragraph boundaries. It never changes words,
// timestamps, or speaker assignments; speaker changes always start a block,
// and long monologues split on sentence endings before becoming unwieldy.
func formatDiarizedTurns(turns []*db.TextTranscriptTurn) string {
	paragraphs := make([]string, 0, len(turns))
	for _, turn := range turns {
		paragraphs = append(paragraphs, splitTurnIntoParagraphs(turn.Content)...)
	}
	return strings.Join(paragraphs, "\n\n")
}

func splitTurnIntoParagraphs(text string) []string {
	words := strings.Fields(text)
	if len(words) == 0 {
		return nil
	}
	paragraphs := make([]string, 0, len(words)/maxParagraphWords+1)
	start, sentenceCount := 0, 0
	for i, word := range words {
		if strings.HasSuffix(word, ".") || strings.HasSuffix(word, "!") || strings.HasSuffix(word, "?") {
			sentenceCount++
		}
		// The word limit is a soft limit: only split after a complete sentence.
		// A single sentence may therefore exceed maxParagraphWords, but it will
		// never be cut in half just to meet the target paragraph size.
		if sentenceCount > 0 && (i+1-start >= maxParagraphWords || sentenceCount >= maxParagraphSentences) {
			paragraphs = append(paragraphs, strings.Join(words[start:i+1], " "))
			start, sentenceCount = i+1, 0
		}
	}
	if start < len(words) {
		paragraphs = append(paragraphs, strings.Join(words[start:], " "))
	}
	return paragraphs
}

// HandleAnalyze runs local spaCy analysis and lemma-frequency lookup --
// both fast, no network -- and writes tokens with empty translations so
// they render immediately. Translation is enqueued as a separate job rather
// than done inline, since it's the slow network-bound step.
func (h *Handlers) HandleAnalyze(ctx context.Context, t *asynq.Task) error {
	id, err := unmarshalPayload(t)
	if err != nil {
		return err
	}

	row, err := h.queries.GetTextByID(ctx, id)
	if err != nil {
		return fmt.Errorf("get text %q: %w", id, err)
	}

	resp, err := h.analyzer.Analyze(ctx, row.Content, row.Language)
	if err != nil {
		return fmt.Errorf("analyze %q: %w", id, err)
	}

	frequencies, ranks, err := h.lookupFrequencies(ctx, row.Language, resp.Tokens)
	if err != nil {
		return fmt.Errorf("get lexeme frequencies for %q: %w", id, err)
	}

	senses, err := h.lookupSenses(ctx, row.Language, resp.Tokens)
	if err != nil {
		return fmt.Errorf("get lemma senses for %q: %w", id, err)
	}

	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := h.queries.WithTx(tx)

	// Lexeme identity is available from the analyzer's lemma/POS even when
	// the offline dictionary has no definition. Materialize every
	// non-punctuation identity during analysis so save/status/unsave flows do
	// not depend on either dictionary coverage or the later LLM pass.
	lexemeKeys := make([]lemmaPosKey, 0, len(resp.Tokens))
	seenLexemes := make(map[lemmaPosKey]struct{}, len(resp.Tokens))
	for _, tok := range resp.Tokens {
		if !needsTranslation(tok.Pos) || tok.Lemma == "" {
			continue
		}
		key := lemmaPosKey{
			lemma: strings.ToLower(tok.Lemma),
			pos:   canonicalLexemePOS(tok.Pos),
		}
		if _, seen := seenLexemes[key]; seen {
			continue
		}
		seenLexemes[key] = struct{}{}
		lexemeKeys = append(lexemeKeys, key)
	}
	lexemeIDs := make(map[lemmaPosKey]pgtype.UUID, len(lexemeKeys))
	if len(lexemeKeys) > 0 {
		lemmas := make([]string, len(lexemeKeys))
		poses := make([]string, len(lexemeKeys))
		for i, key := range lexemeKeys {
			lemmas[i] = key.lemma
			poses[i] = key.pos
		}
		rows, err := qtx.UpsertLexemes(ctx, db.UpsertLexemesParams{
			Language: row.Language,
			Lemmas:   lemmas,
			Poses:    poses,
		})
		if err != nil {
			return fmt.Errorf("upsert lexemes for %q: %w", id, err)
		}
		for _, lexeme := range rows {
			lexemeIDs[lemmaPosKey{lemma: lexeme.Lemma, pos: lexeme.Pos}] = lexeme.ID
		}
	}

	// Idempotent re-processing safety: clears out any tokens from a prior
	// (e.g. Asynq-retried) analysis of this text before inserting.
	if err := qtx.DeleteTextTokens(ctx, id); err != nil {
		return fmt.Errorf("delete existing tokens for %q: %w", id, err)
	}

	for i, tok := range resp.Tokens {
		// Instant dictionary fill: sense_rank=1 is the primary/default
		// translation, shown immediately regardless of whether the lemma
		// turns out to be ambiguous. Remaining senses (rank 2+) go into
		// alt_translations so an ambiguous word already shows plausible
		// alternates before HandleTranslate's LLM pass resolves the
		// contextually-correct one. A lemma missing from the dictionary
		// entirely gets a loading placeholder instead of "" -- it still
		// needs an LLM call (see needsLLM in HandleTranslate) and an empty
		// string reads as "no translation exists" rather than "not
		// resolved yet". Its lexeme identity was already materialized above.
		translation := loadingPlaceholder
		altTranslations := []string{}
		var lexemeSenseID pgtype.UUID
		frequencyKey := lemmaPosKey{
			lemma: strings.ToLower(tok.Lemma),
			pos:   canonicalLexemePOS(tok.Pos),
		}
		lexemeID := lexemeIDs[frequencyKey]
		if !needsTranslation(tok.Pos) {
			// Punctuation never has a dictionary sense and never will --
			// leave it "" rather than loadingPlaceholder so it doesn't sit
			// forever waiting for an LLM call that would only ever answer
			// with nothing (see the matching skip in HandleTranslate).
			translation = ""
		} else if group, ok := senses.lookup(strings.ToLower(tok.Lemma), tok.Pos); ok && len(group.senses) > 0 {
			translation = group.senses[0]
			// A one-sense lexeme is safe immediately. An ambiguous occurrence
			// keeps its UI gloss while its canonical sense id remains NULL until
			// the contextual translator chooses a supplied sense rank.
			if len(group.senses) == 1 {
				lexemeSenseID = group.ids[0]
			}
			if len(group.senses) > 1 {
				altTranslations = group.senses[1:]
			}
		}

		if err := qtx.InsertTextToken(ctx, db.InsertTextTokenParams{
			TextID:          id,
			Position:        int32(i),
			Surface:         tok.Surface,
			Lemma:           tok.Lemma,
			Pos:             tok.Pos,
			Tense:           tok.Tense,
			Mood:            tok.Mood,
			Person:          tok.Person,
			Number:          tok.Number,
			Frequency:       frequencies[frequencyKey],
			FrequencyRank:   ranks[frequencyKey],
			Translation:     translation,
			AltTranslations: altTranslations, // pgx encodes a nil slice as SQL NULL; the column is NOT NULL
			LexemeID:        lexemeID,
			LexemeSenseID:   lexemeSenseID,
			StartOffset:     tok.Start,
			EndOffset:       tok.End,
		}); err != nil {
			return fmt.Errorf("insert token %q for %q: %w", tok.Surface, id, err)
		}
	}

	if err := qtx.MarkTextAnalyzed(ctx, id); err != nil {
		return fmt.Errorf("mark text analyzed %q: %w", id, err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}

	slog.Info("text worker: analysis complete", "text_id", row.ID.String(), "token_count", len(resp.Tokens))

	if err := jobs.Enqueue(ctx, h.jobsClient, jobs.TypeTranslateText, row.ID.String(), asynq.MaxRetry(6)); err != nil {
		// Non-fatal: matching the convention that enqueue failure never
		// fails the job it follows. A text stuck at analyzed_at set /
		// translated_at never set is a visible-in-the-UI degradation
		// (tokens show, lemma fallback covers it) -- rare, since this is
		// only the enqueue call failing (e.g. Redis blip), not the
		// translation job itself, which gets its own long retry budget.
		slog.Error("text worker: failed to enqueue translate job", "text_id", row.ID.String(), "err", err)
	}

	return nil
}

// HandleTranslate backfills contextual translations onto tokens already
// written by HandleAnalyze. Translations feed recognition-mode practice (and
// future features), so a failure gets the same MaxRetry budget as
// analysis/transcript-fetching (see the asynq.MaxRetry(6) passed at each
// Enqueue call site) rather than being treated as skippable -- the error is
// returned so Asynq retries with backoff, and it's only swallowed
// (translated_at set with empty translations, handler returns nil) once
// retries are exhausted. This keeps "timestamp presence is the only status
// signal" true -- translated_at
// always ends up set, just not before every retry has had its shot.
func (h *Handlers) HandleTranslate(ctx context.Context, t *asynq.Task) error {
	id, tokenPosition, err := unmarshalPayloadWithPosition(t)
	if err != nil {
		return err
	}

	row, err := h.queries.GetTextByID(ctx, id)
	if err != nil {
		return fmt.Errorf("get text %q: %w", id, err)
	}

	tokens, err := h.queries.GetTextTokens(ctx, id)
	if err != nil {
		return fmt.Errorf("get text tokens %q: %w", id, err)
	}
	if tokenPosition != nil {
		filtered := make([]*db.TextToken, 0, 1)
		for _, tok := range tokens {
			if tok.Position == *tokenPosition {
				filtered = append(filtered, tok)
				break
			}
		}
		if len(filtered) == 0 {
			return fmt.Errorf("token position %d not found in text %q", *tokenPosition, id)
		}
		tokens = filtered
	}

	targetLang := row.TargetLanguage
	if targetLang == "" {
		targetLang = "en"
	}

	analyzerTokens := make([]*analyzerv1.AnalyzerToken, len(tokens))
	for i, tok := range tokens {
		analyzerTokens[i] = &analyzerv1.AnalyzerToken{
			Surface: tok.Surface,
			Lemma:   tok.Lemma,
			Pos:     tok.Pos,
			Tense:   tok.Tense,
			Mood:    tok.Mood,
			Person:  tok.Person,
			Number:  tok.Number,
			Start:   tok.StartOffset,
			End:     tok.EndOffset,
		}
	}

	// Only lemmas the dictionary can't confidently answer for (needsLLM --
	// either more than one sense, or no dictionary entry at all) need an
	// LLM call. Everything else already got its context-independent
	// translation written by HandleAnalyze. Recomputed here rather than
	// persisted, so this stage can never fall out of sync with the
	// ambiguity/coverage HandleAnalyze used to fill alt_translations.
	senses, err := h.lookupSenses(ctx, row.Language, analyzerTokens)
	if err != nil {
		return fmt.Errorf("get lemma senses for %q: %w", id, err)
	}

	needsLLMTokens := make([]TranslateToken, 0, len(tokens))
	for _, tok := range tokens {
		if !needsTranslation(tok.Pos) {
			continue
		}
		group, _ := senses.lookup(strings.ToLower(tok.Lemma), tok.Pos)
		if group.needsLLM() {
			options := make([]DictionarySense, len(group.senses))
			for i, gloss := range group.senses {
				options[i] = DictionarySense{Rank: int32(i + 1), Translation: gloss}
			}
			needsLLMTokens = append(needsLLMTokens, TranslateToken{
				Position: tok.Position,
				Surface:  tok.Surface,
				Lemma:    tok.Lemma,
				Pos:      tok.Pos,
				Senses:   options,
			})
		}
	}

	translations := map[int32]TokenTranslation{}
	if len(needsLLMTokens) == 0 {
		slog.Info("text worker: no tokens need an LLM call, skipping translation", "text_id", row.ID.String())
	} else if translations, err = h.translator.Translate(ctx, row.Content, needsLLMTokens, row.Language, targetLang); err != nil {
		retried, _ := asynq.GetRetryCount(ctx)
		maxRetry, _ := asynq.GetMaxRetry(ctx)
		if retried < maxRetry {
			return fmt.Errorf("translate %q: %w", id, err)
		}
		slog.Error("text worker: translation failed after final retry, continuing without translations", "text_id", row.ID.String(), "err", err)
		translations = map[int32]TokenTranslation{}
	}

	// Materialize the LLM's normalized lemma-level senses before updating
	// tokens. A single provisional row is shared by every occurrence of the
	// same lexeme/rank, and the deterministic key makes Asynq retries
	// idempotent.
	provisionalSenseIDs := make(map[pgtype.UUID]map[int32]pgtype.UUID)
	provisionalByKey := make(map[string]provisionalSenseCandidate)
	for _, tok := range tokens {
		tr, ok := translations[tok.Position]
		if !ok || !tok.LexemeID.Valid || len(tr.ProvisionalSenses) == 0 {
			continue
		}
		if group, found := senses.lookup(strings.ToLower(tok.Lemma), tok.Pos); found && len(group.senses) > 0 {
			// The model may echo the field for a dictionary-backed token; only
			// missing dictionary groups create provisional rows.
			continue
		}
		for _, candidate := range tr.ProvisionalSenses {
			if candidate.Rank <= 0 || strings.TrimSpace(candidate.Translation) == "" {
				continue
			}
			key := fmt.Sprintf("llm:%s:%d", tok.LexemeID.String(), candidate.Rank)
			if _, exists := provisionalByKey[key]; exists {
				continue
			}
			provisionalByKey[key] = provisionalSenseCandidate{
				LexemeID:  tok.LexemeID,
				SenseKey:  key,
				SenseRank: candidate.Rank,
				Gloss:     strings.TrimSpace(candidate.Translation),
			}
		}
	}

	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := h.queries.WithTx(tx)
	if len(provisionalByKey) > 0 {
		candidates := make([]provisionalSenseCandidate, 0, len(provisionalByKey))
		for _, candidate := range provisionalByKey {
			candidates = append(candidates, candidate)
		}
		lexemeIDs := make([]pgtype.UUID, len(candidates))
		senseKeys := make([]string, len(candidates))
		senseRanks := make([]int32, len(candidates))
		translationsForSense := make([]string, len(candidates))
		for i, candidate := range candidates {
			lexemeIDs[i] = candidate.LexemeID
			senseKeys[i] = candidate.SenseKey
			senseRanks[i] = candidate.SenseRank
			translationsForSense[i] = candidate.Gloss
		}
		rows, err := qtx.UpsertProvisionalLexemeSenses(ctx, db.UpsertProvisionalLexemeSensesParams{
			LexemeIds:    lexemeIDs,
			SenseKeys:    senseKeys,
			SenseRanks:   senseRanks,
			Translations: translationsForSense,
		})
		if err != nil {
			return fmt.Errorf("upsert provisional lemma senses for %q: %w", id, err)
		}
		for _, sense := range rows {
			if _, ok := provisionalSenseIDs[sense.LexemeID]; !ok {
				provisionalSenseIDs[sense.LexemeID] = make(map[int32]pgtype.UUID)
			}
			provisionalSenseIDs[sense.LexemeID][sense.SenseRank] = sense.ID
		}
	}

	for _, tok := range tokens {
		tr, ok := translations[tok.Position]
		if !ok {
			continue
		}
		alts := tr.Alts
		if alts == nil {
			alts = []string{}
		}
		lexemeSenseID := senseIDForRank(senses, tok, tr.SenseRank)
		if !lexemeSenseID.Valid && tr.ProvisionalSenseRank > 0 && tok.LexemeID.Valid {
			lexemeSenseID = provisionalSenseIDs[tok.LexemeID][tr.ProvisionalSenseRank]
		}
		// Keep the in-memory token aligned with the row being written so
		// passive reappearance capture below records the resolved sense too.
		tok.LexemeSenseID = lexemeSenseID
		if err := qtx.UpdateTokenTranslation(ctx, db.UpdateTokenTranslationParams{
			Translation:     tr.Primary,
			AltTranslations: alts,
			LexemeSenseID:   lexemeSenseID,
			TextID:          id,
			Position:        tok.Position,
		}); err != nil {
			return fmt.Errorf("update translation for token %d of %q: %w", tok.Position, id, err)
		}
	}

	// Any word already saved from this text before this job ran (SaveWord
	// reads the token's translation at save time) got written with an empty
	// translation -- fill those in now that the tokens have one.
	if err := qtx.BackfillWordContextTranslations(ctx, id); err != nil {
		return fmt.Errorf("backfill word context translations %q: %w", id, err)
	}
	if err := qtx.BackfillUserWordPrimaryTranslations(ctx, id); err != nil {
		return fmt.Errorf("backfill saved word translations %q: %w", id, err)
	}

	if tokenPosition == nil {
		if err := qtx.MarkTextTranslated(ctx, id); err != nil {
			return fmt.Errorf("mark text translated %q: %w", id, err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}

	slog.Info("text worker: translation complete", "text_id", row.ID.String(), "translated_count", len(translations))

	h.captureReappearedContexts(ctx, row, tokens, translations)

	return nil
}

// captureReappearedContexts auto-captures a word_contexts row for any
// already-saved lemma that reappears in this text, so recall's context
// pool keeps growing as the user reads more without requiring them to
// explicitly re-save a word every time they see it again. Best-effort:
// runs after the translation transaction commits (translations must exist
// first) and never fails the job -- mirrors this handler's existing
// tolerance for translation failures.
func (h *Handlers) captureReappearedContexts(ctx context.Context, row *db.Text, tokens []*db.TextToken, translations map[int32]TokenTranslation) {
	// Keyed by lexeme, matching vocabulary identity: a word reappearing in a
	// different sense than the one it was saved from is still the same word,
	// and its new context is exactly what makes the sense list on the vocab
	// page worth having.
	firstOccurrence := make(map[pgtype.UUID]*db.TextToken, len(tokens))
	lexemeIDs := make([]pgtype.UUID, 0, len(tokens))
	for _, tok := range tokens {
		if !tok.LexemeID.Valid {
			continue
		}
		if _, seen := firstOccurrence[tok.LexemeID]; !seen {
			firstOccurrence[tok.LexemeID] = tok
			lexemeIDs = append(lexemeIDs, tok.LexemeID)
		}
	}
	if len(lexemeIDs) == 0 {
		return
	}

	matches, err := h.queries.GetUserWordsByLexemeIDs(ctx, db.GetUserWordsByLexemeIDsParams{
		UserID: row.UserID, LexemeIds: lexemeIDs,
	})
	if err != nil {
		slog.Error("text worker: reappearance lookup failed", "text_id", row.ID.String(), "err", err)
		return
	}

	for _, uw := range matches {
		tok := firstOccurrence[uw.LexemeID]
		if tok == nil {
			continue
		}
		translation, altTranslations := tok.Translation, tok.AltTranslations
		if tr, ok := translations[tok.Position]; ok {
			translation, altTranslations = tr.Primary, tr.Alts
		}
		if altTranslations == nil {
			altTranslations = []string{}
		}

		snippet, start, end := vocab.ExtractSnippetWithOffsets(row.Content, tok.StartOffset, tok.EndOffset)
		if err := h.queries.InsertWordContext(ctx, db.InsertWordContextParams{
			ID:              uw.ID,
			TextID:          row.ID,
			StartOffset:     start,
			EndOffset:       end,
			TokenPosition:   tok.Position,
			Snippet:         snippet,
			Pos:             tok.Pos,
			Translation:     translation,
			AltTranslations: altTranslations,
			LexemeSenseID:   tok.LexemeSenseID,
		}); err != nil {
			slog.Error("text worker: reappearance context insert failed", "text_id", row.ID.String(), "lemma", uw.Lemma, "err", err)
			continue
		}
		if err := h.queries.TrimWordContexts(ctx, db.TrimWordContextsParams{UserWordID: uw.ID, Limit: vocab.MaxContextsPerWord}); err != nil {
			slog.Error("text worker: reappearance context trim failed", "text_id", row.ID.String(), "lemma", uw.Lemma, "err", err)
		}
	}
}

// loadingPlaceholder stands in for a token's translation when neither the
// dictionary nor (yet) the LLM has one -- distinct from "" so the frontend
// can tell "still resolving" apart from "no translation available".
// HandleTranslate overwrites it once the LLM call for that token lands; if
// every retry is exhausted it's what's left showing, same as any other
// degraded-but-visible fallback in this pipeline.
const loadingPlaceholder = "…"

// needsTranslation reports whether a token's pos is worth a dictionary
// lookup / LLM call at all. Punctuation is the only pos the analyzer keeps
// (analyzer/server.py filters out whitespace-only tokens, not punctuation,
// since punctuation still needs its position/frequency for the UI) that
// can never carry a translation -- sending it to the LLM only wastes
// prompt space, and it would otherwise sit at loadingPlaceholder forever
// since HandleTranslate has nothing to overwrite it with.
func needsTranslation(pos string) bool {
	return pos != "PUNCT"
}

// lemmaPosKey groups dictionary senses the same way translation-relevant
// ambiguity actually works: by lemma *and* part of speech, since e.g. verb
// forms of "llamar" and the noun "llama" share a lemma-adjacent surface
// but never share a sense set.
type lemmaPosKey struct {
	lemma string
	pos   string
}

// canonicalLexemePOS keeps frequency lookup aligned with the dictionary's
// lexeme identity. AUX is the one UD tag intentionally folded into VERB:
// Wiktionary-backed lexemes have no AUX entries, while the analyzer can tag
// auxiliary/copular uses of the same verb as AUX.
func canonicalLexemePOS(pos string) string {
	if pos == "AUX" {
		return "VERB"
	}
	return pos
}

// senseGroup is every dictionary sense for one (lemma, pos) pair, ordered
// primary-first (sense_rank=1 first, per GetLemmaSenses' ORDER BY).
type senseGroup struct {
	senses    []string
	ids       []pgtype.UUID
	ambiguous bool // more than one sense -- sense_rank=1 might be wrong for a given occurrence
}

type provisionalSenseCandidate struct {
	LexemeID  pgtype.UUID
	SenseKey  string
	SenseRank int32
	Gloss     string
}

// needsLLM reports whether a (lemma, pos) pair's translation can't be
// trusted from the dictionary alone: either it has more than one sense (the
// dictionary can't say which one fits this occurrence), or the dictionary
// has no entry for it at all (a zero-value senseGroup, e.g. a missing map
// key -- ambiguous is false but there's still nothing to trust).
func (g senseGroup) needsLLM() bool {
	return g.ambiguous || len(g.senses) == 0
}

// senseIndex is every dictionary sense group, keyed by (lemma, pos).
type senseIndex map[lemmaPosKey]senseGroup

// lookup finds the sense group for a (lemma, pos) pair, falling back from
// AUX to VERB when there's no direct hit. AUX is Universal Dependencies'
// tag for a verb used auxiliarily/as a copula (ser, estar, haber, ir,
// poder, querer, deber...) -- the same lexeme and sense as its VERB form,
// just a different syntactic role, so it's the one POS split safe to
// collapse here. build_sense_dict.py's kaikki-to-UPOS mapping never
// produces AUX (Wiktionary has no such category), so these lemmas would
// otherwise always miss the dictionary and cost an LLM call for a
// translation the dictionary already has under VERB. Other POS splits
// (e.g. DET/PRON/ADJ quantifiers) are genuine curation gaps, not this kind
// of function-tag relabeling, and are handled by adding entries to
// CLOSED_CLASS_TRANSLATIONS instead.
func (idx senseIndex) lookup(lemma, pos string) (senseGroup, bool) {
	if g, ok := idx[lemmaPosKey{lemma: lemma, pos: pos}]; ok {
		return g, true
	}
	if pos == "AUX" {
		if g, ok := idx[lemmaPosKey{lemma: lemma, pos: "VERB"}]; ok {
			return g, true
		}
	}
	return senseGroup{}, false
}

// senseIDForRank translates the model's one-based dictionary rank back to
// the database identity. Rank 0, an invalid rank, or a missing group stays
// NULL so callers can treat the occurrence as unresolved rather than silently
// attaching the first sense.
func senseIDForRank(idx senseIndex, token *db.TextToken, rank int32) pgtype.UUID {
	if rank <= 0 {
		return pgtype.UUID{}
	}
	group, ok := idx.lookup(strings.ToLower(token.Lemma), token.Pos)
	if !ok || int(rank) > len(group.ids) {
		return pgtype.UUID{}
	}
	return group.ids[rank-1]
}

// lookupSenses batches a dictionary sense lookup for every distinct lemma
// across tokens, grouped by (lemma, pos). Shared by HandleAnalyze (to fill
// the instant default translation) and HandleTranslate (to decide which
// tokens are worth an LLM call) so the two stages can never disagree about
// what counts as ambiguous.
func (h *Handlers) lookupSenses(ctx context.Context, language string, tokens []*analyzerv1.AnalyzerToken) (senseIndex, error) {
	lemmaSet := make(map[string]struct{}, len(tokens))
	for _, tok := range tokens {
		if tok.Lemma != "" {
			lemmaSet[strings.ToLower(tok.Lemma)] = struct{}{}
		}
	}
	lemmas := make([]string, 0, len(lemmaSet))
	for lemma := range lemmaSet {
		lemmas = append(lemmas, lemma)
	}

	groups := make(senseIndex)
	if len(lemmas) == 0 {
		return groups, nil
	}

	rows, err := h.queries.GetLemmaSenses(ctx, db.GetLemmaSensesParams{
		Language: language,
		Lemmas:   lemmas,
	})
	if err != nil {
		return nil, fmt.Errorf("get lemma senses: %w", err)
	}
	for _, r := range rows {
		key := lemmaPosKey{lemma: r.Lemma, pos: r.Pos}
		g := groups[key]
		g.senses = append(g.senses, r.Translation)
		g.ids = append(g.ids, r.LexemeSenseID)
		groups[key] = g
	}
	for key, g := range groups {
		g.ambiguous = len(g.senses) > 1
		groups[key] = g
	}
	return groups, nil
}

// lookupFrequencies batches a lexeme-level frequency lookup for every
// distinct (lemma, POS) pair across tokens. The query falls back to the
// lemma-level total when a sampled POS split is unavailable.
func (h *Handlers) lookupFrequencies(ctx context.Context, language string, tokens []*analyzerv1.AnalyzerToken) (map[lemmaPosKey]float64, map[lemmaPosKey]int32, error) {
	keySet := make(map[lemmaPosKey]struct{}, len(tokens))
	for _, tok := range tokens {
		if tok.Lemma != "" {
			keySet[lemmaPosKey{
				lemma: strings.ToLower(tok.Lemma),
				pos:   canonicalLexemePOS(tok.Pos),
			}] = struct{}{}
		}
	}
	keys := make([]lemmaPosKey, 0, len(keySet))
	for key := range keySet {
		keys = append(keys, key)
	}

	frequencies := make(map[lemmaPosKey]float64, len(keys))
	ranks := make(map[lemmaPosKey]int32, len(keys))
	if len(keys) == 0 {
		return frequencies, ranks, nil
	}

	lemmas := make([]string, len(keys))
	poses := make([]string, len(keys))
	for i, key := range keys {
		lemmas[i] = key.lemma
		poses[i] = key.pos
	}

	rows, err := h.queries.GetLexemeFrequencies(ctx, db.GetLexemeFrequenciesParams{
		Language: language,
		Lemmas:   lemmas,
		Poses:    poses,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("get lexeme frequencies: %w", err)
	}
	for _, r := range rows {
		key := lemmaPosKey{lemma: r.Lemma, pos: r.Pos}
		frequencies[key] = r.Frequency
		ranks[key] = r.Rank
	}
	return frequencies, ranks, nil
}
