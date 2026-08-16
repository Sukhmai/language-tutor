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
	"github.com/sukhmai/language-tutor/internal/youtube"
)

// Handlers holds the Asynq task handlers for the text pipeline: fetching a
// YouTube transcript, running local spaCy analysis, and backfilling
// contextual translations. Registered onto an asynq.ServeMux in
// cmd/worker/main.go -- Asynq's server owns retries/backoff/DLQ, so these
// handlers just do the work and return an error (retry) or nil (done).
type Handlers struct {
	pool       *pgxpool.Pool
	queries    *db.Queries
	analyzer   AnalyzerClient
	translator TranslatorClient
	segmenter  TranscriptSegmenter
	youtube    *youtube.Client
	jobsClient *asynq.Client
}

func NewHandlers(pool *pgxpool.Pool, analyzer AnalyzerClient, translator TranslatorClient, segmenter TranscriptSegmenter, yt *youtube.Client, jobsClient *asynq.Client) *Handlers {
	return &Handlers{
		pool:       pool,
		queries:    db.New(pool),
		analyzer:   analyzer,
		translator: translator,
		segmenter:  segmenter,
		youtube:    yt,
		jobsClient: jobsClient,
	}
}

func unmarshalPayload(t *asynq.Task) (pgtype.UUID, error) {
	var payload jobs.TextPayload
	if err := json.Unmarshal(t.Payload(), &payload); err != nil {
		return pgtype.UUID{}, fmt.Errorf("unmarshal payload: %w", err)
	}
	var id pgtype.UUID
	if err := id.Scan(payload.TextID); err != nil {
		return pgtype.UUID{}, fmt.Errorf("parse text id %q: %w", payload.TextID, err)
	}
	return id, nil
}

// HandleFetchTranscript downloads a YouTube transcript and writes it as the
// text's content, then hands off to HandleAnalyze via the analyze queue. On
// failure it returns the error so Asynq retries with backoff; once
// TypeFetchTranscript's MaxRetry is exhausted, Asynq archives the task and
// the text row is left with empty content / analyzed_at unset -- visible in
// the UI as "still processing" rather than erroring out silently.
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

	transcript, err := h.youtube.FetchTranscript(ctx, videoID, row.Language)
	if err != nil {
		return fmt.Errorf("fetch transcript for %q: %w", id, err)
	}

	// Auto-captions arrive as one unpunctuated run of text; resegmenting via
	// LLM is best-effort -- a failure here shouldn't burn another yt-dlp
	// fetch on Asynq retry, so we fall back to the raw transcript and let
	// analysis proceed on the (less readable) unsegmented text.
	if segmented, err := h.segmenter.Segment(ctx, transcript, row.Language); err != nil {
		slog.Error("text worker: transcript segmentation failed, continuing with raw transcript", "text_id", row.ID.String(), "err", err)
	} else {
		transcript = segmented
	}

	if err := h.queries.UpdateTextContent(ctx, db.UpdateTextContentParams{
		Content: transcript,
		ID:      id,
	}); err != nil {
		return fmt.Errorf("update text content %q: %w", id, err)
	}

	slog.Info("text worker: transcript fetched", "text_id", row.ID.String(), "video_id", videoID)

	if err := jobs.Enqueue(ctx, h.jobsClient, jobs.TypeAnalyzeText, row.ID.String(), asynq.MaxRetry(3)); err != nil {
		return fmt.Errorf("enqueue analyze for %q: %w", id, err)
	}
	return nil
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
		return fmt.Errorf("get lemma frequencies for %q: %w", id, err)
	}

	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := h.queries.WithTx(tx)

	// Idempotent re-processing safety: clears out any tokens from a prior
	// (e.g. Asynq-retried) analysis of this text before inserting.
	if err := qtx.DeleteTextTokens(ctx, id); err != nil {
		return fmt.Errorf("delete existing tokens for %q: %w", id, err)
	}

	for i, tok := range resp.Tokens {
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
			Frequency:       frequencies[strings.ToLower(tok.Lemma)],
			FrequencyRank:   ranks[strings.ToLower(tok.Lemma)],
			Translation:     "",
			AltTranslations: []string{}, // pgx encodes a nil slice as SQL NULL; the column is NOT NULL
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

	if err := jobs.Enqueue(ctx, h.jobsClient, jobs.TypeTranslateText, row.ID.String(), asynq.MaxRetry(2)); err != nil {
		// Non-fatal: matching the convention that enrichment enqueue
		// failure never fails the job it follows. A text stuck at
		// analyzed_at set / translated_at never set is an acceptable,
		// visible-in-the-UI degradation (tokens show, lemma fallback
		// covers it).
		slog.Error("text worker: failed to enqueue translate job", "text_id", row.ID.String(), "err", err)
	}

	return nil
}

// HandleTranslate backfills contextual translations onto tokens already
// written by HandleAnalyze. translated_at is set whether or not the
// translation call itself succeeds (this handler always returns nil), so
// "timestamp presence is the only status signal" holds and frontend polling
// has a real stopping condition. Translation is a nice-to-have enrichment,
// not an essential pipeline step -- unlike HandleAnalyze/HandleFetchTranscript,
// its failures are deliberately not retried at the job level; the
// per-attempt retry already lives inside translator_client.go's
// generateWithRetry (fast, in-call backoff for a single Gemini call).
func (h *Handlers) HandleTranslate(ctx context.Context, t *asynq.Task) error {
	id, err := unmarshalPayload(t)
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

	translations, err := h.translator.Translate(ctx, row.Content, analyzerTokens, row.Language, targetLang)
	if err != nil {
		slog.Error("text worker: translation failed, continuing without translations", "text_id", row.ID.String(), "err", err)
		translations = map[int32]TokenTranslation{}
	}

	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := h.queries.WithTx(tx)

	for _, tok := range tokens {
		tr, ok := translations[tok.Position]
		if !ok {
			continue
		}
		alts := tr.Alts
		if alts == nil {
			alts = []string{}
		}
		if err := qtx.UpdateTokenTranslation(ctx, db.UpdateTokenTranslationParams{
			Translation:     tr.Primary,
			AltTranslations: alts,
			TextID:          id,
			Position:        tok.Position,
		}); err != nil {
			return fmt.Errorf("update translation for token %d of %q: %w", tok.Position, id, err)
		}
	}

	if err := qtx.MarkTextTranslated(ctx, id); err != nil {
		return fmt.Errorf("mark text translated %q: %w", id, err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}

	slog.Info("text worker: translation complete", "text_id", row.ID.String(), "translated_count", len(translations))
	return nil
}

// lookupFrequencies batches a lemma-level frequency lookup for every
// distinct lemma across tokens, keyed by lowercased lemma.
func (h *Handlers) lookupFrequencies(ctx context.Context, language string, tokens []*analyzerv1.AnalyzerToken) (map[string]float64, map[string]int32, error) {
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

	frequencies := make(map[string]float64, len(lemmas))
	ranks := make(map[string]int32, len(lemmas))
	if len(lemmas) == 0 {
		return frequencies, ranks, nil
	}

	rows, err := h.queries.GetLemmaFrequencies(ctx, db.GetLemmaFrequenciesParams{
		Language: language,
		Lemmas:   lemmas,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("get lemma frequencies: %w", err)
	}
	for _, r := range rows {
		frequencies[r.Lemma] = r.Frequency
		ranks[r.Lemma] = r.Rank
	}
	return frequencies, ranks, nil
}
