package text

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sukhmai/language-tutor/internal/analytics"
	"github.com/sukhmai/language-tutor/internal/db"
	analyzerv1 "github.com/sukhmai/language-tutor/internal/gen/analyzer/v1"
	"github.com/sukhmai/language-tutor/internal/jobs"
	"github.com/sukhmai/language-tutor/internal/languages"
	"github.com/sukhmai/language-tutor/internal/media"
	"github.com/sukhmai/language-tutor/internal/videopractice"
	"github.com/sukhmai/language-tutor/internal/vocab"
	"github.com/sukhmai/language-tutor/internal/youtube"
)

var errAudioTranscriberNotConfigured = errors.New("audio transcriber is not configured")

const assemblyAIAudioURLTTL = 2 * time.Hour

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
	media       media.Store
	jobsClient  *asynq.Client
	analytics   *analytics.Client
	preparing   bool // operator preparation runs follow-up stages synchronously
}

func NewHandlers(pool *pgxpool.Pool, analyzer AnalyzerClient, translator TranslatorClient, segmenter TranscriptSegmenter, transcriber AudioTranscriber, yt *youtube.Client, mediaStore media.Store, jobsClient *asynq.Client, analyticsClient *analytics.Client) *Handlers {
	return &Handlers{
		pool:        pool,
		queries:     db.New(pool),
		analyzer:    analyzer,
		translator:  translator,
		segmenter:   segmenter,
		transcriber: transcriber,
		youtube:     yt,
		media:       mediaStore,
		jobsClient:  jobsClient,
		analytics:   analyticsClient,
	}
}

// InstrumentJob reports only terminal failures, after Asynq has exhausted the
// configured retries. Transient attempts remain operational logs rather than
// inflating product failure rates.
func (h *Handlers) InstrumentJob(taskType string, handler asynq.HandlerFunc) asynq.HandlerFunc {
	return func(ctx context.Context, task *asynq.Task) error {
		started := time.Now()
		err := handler(ctx, task)
		if err == nil {
			return nil
		}
		retryCount, _ := asynq.GetRetryCount(ctx)
		maxRetry, _ := asynq.GetMaxRetry(ctx)
		if retryCount < maxRetry {
			return err
		}
		id, parseErr := unmarshalPayload(task)
		if parseErr != nil {
			return err
		}
		row, lookupErr := h.queries.GetTextByID(ctx, id)
		if lookupErr == nil && row.Source == "youtube" {
			h.analytics.CaptureOnce(row.UserID.String(), "video processing failed", row.ID.String()+":"+taskType, map[string]any{
				"text_id": row.ID.String(), "language": row.Language, "target_language": row.TargetLanguage, "stage": taskType,
				"retry_count": retryCount, "attempt_duration_ms": time.Since(started).Milliseconds(),
			})
		}
		return err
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
	if h.media != nil {
		if err := h.fetchDiarizedTranscript(ctx, id, row, videoID); err == nil {
			return nil
		} else {
			slog.Error("text worker: audio transcript unavailable; falling back to captions", "text_id", row.ID.String(), "video_id", videoID, "err", err)
		}
	}

	transcript, err := h.fetchCaptions(ctx, videoID, row.Language)
	if err != nil {
		return fmt.Errorf("fetch transcript for %q: %w", id, err)
	}
	detectedLanguage := ""
	if !h.preparing {
		detectedLanguage, _ = languages.DetectText(captionSample(transcript))
	}

	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin transcript download tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := h.queries.WithTx(tx)
	rehomedFrom, err := h.rehomeToDetectedLanguage(ctx, qtx, row, nil, detectedLanguage)
	if err != nil {
		return err
	}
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
	h.captureRehome(row, rehomedFrom, "captions")

	if err := jobs.Enqueue(ctx, h.jobsClient, jobs.TypeFormatTranscript, row.ID.String(), asynq.MaxRetry(6)); err != nil {
		return fmt.Errorf("enqueue format transcript for %q: %w", id, err)
	}
	return nil
}

// A material second language candidate asks the learner which language to study.
const secondAudioLanguageCutoff = 0.15

func audioLanguageDecision(transcript *DiarizedTranscript) (string, []string, bool) {
	best := transcript.Language
	if !slices.Contains(languages.Codes(), best) {
		best = ""
	}
	// The provider lists candidates by score, but sort locally so the rule
	// remains stable if it changes the response order.
	candidates := append([]LanguageCandidate(nil), transcript.LanguageCandidates...)
	slices.SortFunc(candidates, func(a, b LanguageCandidate) int { return cmp.Compare(b.Confidence, a.Confidence) })
	options := make([]string, 0, 2)
	for _, candidate := range candidates {
		if slices.Contains(languages.Codes(), candidate.Code) && !slices.Contains(options, candidate.Code) {
			options = append(options, candidate.Code)
			if len(options) == 2 {
				break
			}
		}
	}
	if len(options) > 0 {
		best = options[0]
	}
	if len(options) < 2 {
		return best, options, best == ""
	}
	for _, candidate := range candidates {
		if candidate.Code == options[1] {
			return best, options, candidate.Confidence >= secondAudioLanguageCutoff
		}
	}
	return best, options, false
}

// captionSampleRunes bounds how much caption text language detection reads.
const captionSampleRunes = 1500

func captionSample(transcript string) string {
	if runes := []rune(transcript); len(runes) > captionSampleRunes {
		return string(runes[:captionSampleRunes])
	}
	return transcript
}

// fetchCaptions tries the course's own language first, then the other
// supported ones: a video with no caption track in the submitted language may
// simply be in the other one, which language detection then re-homes.
func (h *Handlers) fetchCaptions(ctx context.Context, videoID, preferred string) (string, error) {
	candidates := []string{preferred}
	if !h.preparing {
		for _, code := range languages.Codes() {
			if code != preferred {
				candidates = append(candidates, code)
			}
		}
	}
	var lastErr error
	for _, language := range candidates {
		transcript, err := h.youtube.FetchTranscript(ctx, videoID, language)
		if err == nil {
			return transcript, nil
		}
		lastErr = err
	}
	return "", lastErr
}

// rehomeToDetectedLanguage moves a video's thread, text and audio track to the
// course that teaches the language actually spoken in it, when that differs
// from the course it was submitted under. It runs inside the caller's
// transaction so the move commits with the transcript, and updates row to
// match. It returns the language the video was submitted under, or "" when
// nothing moved. The frontend notices the thread's course no longer matches
// the learner's active one and switches them (see the thread page).
func (h *Handlers) rehomeToDetectedLanguage(ctx context.Context, qtx *db.Queries, row *db.Text, audioTrackID *pgtype.UUID, detected string) (string, error) {
	if h.preparing {
		return "", nil
	}
	return RehomeText(ctx, qtx, row, audioTrackID, detected)
}

// RehomeText is rehomeToDetectedLanguage without the worker's preparing guard,
// shared with the API's ConfirmTextLanguage, which re-homes to the learner's
// answer instead of a detection.
func RehomeText(ctx context.Context, qtx *db.Queries, row *db.Text, audioTrackID *pgtype.UUID, detected string) (string, error) {
	if detected == "" || detected == row.Language {
		return "", nil
	}
	pair, ok := languages.PairFor(detected, row.TargetLanguage)
	if !ok {
		slog.Warn("text worker: detected language has no course; keeping submitted course", "text_id", row.ID.String(), "detected", detected)
		return "", nil
	}
	if err := qtx.SetThreadCourse(ctx, db.SetThreadCourseParams{ID: row.ThreadID, Language: pair.Language, TargetLanguage: pair.TargetLanguage}); err != nil {
		return "", fmt.Errorf("re-home thread %q: %w", row.ThreadID, err)
	}
	if err := qtx.SetTextCourse(ctx, db.SetTextCourseParams{ID: row.ID, Language: pair.Language, TargetLanguage: pair.TargetLanguage}); err != nil {
		return "", fmt.Errorf("re-home text %q: %w", row.ID, err)
	}
	if audioTrackID != nil {
		if err := qtx.SetTextAudioTrackLanguage(ctx, db.SetTextAudioTrackLanguageParams{ID: *audioTrackID, Language: pair.Language}); err != nil {
			return "", fmt.Errorf("re-home audio track %q: %w", *audioTrackID, err)
		}
	}
	from := row.Language
	row.Language, row.TargetLanguage = pair.Language, pair.TargetLanguage
	return from, nil
}

// captureRehome records a committed re-home. via is the evidence used.
func (h *Handlers) captureRehome(row *db.Text, from, via string) {
	if from == "" {
		return
	}
	slog.Info("text worker: video re-homed to detected language", "text_id", row.ID.String(), "from", from, "to", row.Language, "via", via)
	h.analytics.Capture(row.UserID.String(), "video language detected", map[string]any{
		"text_id": row.ID.String(), "thread_id": row.ThreadID.String(),
		"from_language": from, "language": row.Language, "target_language": row.TargetLanguage, "via": via,
	})
}

func (h *Handlers) fetchDiarizedTranscript(ctx context.Context, id pgtype.UUID, row *db.Text, videoID string) error {
	if h.media == nil {
		return fmt.Errorf("durable audio storage is not configured")
	}
	pipelineStartedAt := time.Now()
	logStage := func(stage string, startedAt time.Time) int64 {
		durationMS := time.Since(startedAt).Milliseconds()
		slog.Info("text worker: video processing stage complete", "text_id", row.ID.String(), "video_id", videoID, "stage", stage, "duration_ms", durationMS, "total_duration_ms", time.Since(pipelineStartedAt).Milliseconds())
		return durationMS
	}

	downloadStartedAt := time.Now()
	audio, err := h.youtube.DownloadAudio(ctx, videoID)
	if err != nil {
		return err
	}
	downloadDurationMS := logStage("youtube_audio_download", downloadStartedAt)
	defer audio.Cleanup()

	r2StoreStartedAt := time.Now()
	stored, err := h.media.StoreFile(ctx, audio.Path, "texts/"+row.ID.String()+"/audio")
	if err != nil {
		return err
	}
	r2StoreDurationMS := logStage("r2_audio_store", r2StoreStartedAt)

	assetPersistStartedAt := time.Now()
	track, err := h.persistAudioAsset(ctx, id, row.Language, stored)
	if err != nil {
		return err
	}
	assetPersistDurationMS := logStage("audio_asset_persist", assetPersistStartedAt)
	slog.Info("text worker: YouTube audio downloaded", "text_id", row.ID.String(), "video_id", videoID, "yt_dlp_path", audio.YtDlpPath, "yt_dlp_version", audio.YtDlpVersion, "player_client", audio.PlayerClient, "site_required_delay", audio.SiteRequiredDelay)

	if h.transcriber == nil {
		return errAudioTranscriberNotConfigured
	}

	presignStartedAt := time.Now()
	audioURL, err := h.media.PresignGet(ctx, stored.Key, assemblyAIAudioURLTTL)
	if err != nil {
		return fmt.Errorf("presign audio for transcription: %w", err)
	}
	presignDurationMS := logStage("r2_audio_presign", presignStartedAt)

	transcribeStartedAt := time.Now()
	opts := TranscribeOptions{Language: row.Language}
	if !h.preparing {
		// Operator preparation forces the language it was told to prepare.
		opts.DetectAmong = languages.Codes()
	}
	transcript, err := h.transcriber.Transcribe(ctx, audioURL, opts)
	if err != nil {
		return err
	}
	transcribeDurationMS := logStage("assemblyai_transcription", transcribeStartedAt)
	detectedLanguage, candidateLanguages, askLanguage := audioLanguageDecision(transcript)
	askLanguage = askLanguage && !h.preparing
	if askLanguage {
		slog.Info("text worker: multiple audio language candidates; asking learner", "text_id", row.ID.String(), "guess", detectedLanguage, "candidate_count", len(candidateLanguages))
	}
	languageGuess := detectedLanguage
	if askLanguage {
		detectedLanguage = ""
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

	transcriptPersistStartedAt := time.Now()
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin diarized transcript tx: %w", err)
	}
	defer tx.Rollback(ctx)
	qtx := h.queries.WithTx(tx)
	rehomedFrom, err := h.rehomeToDetectedLanguage(ctx, qtx, row, &track.ID, detectedLanguage)
	if err != nil {
		return err
	}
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
	if err := qtx.DeleteAudioTranscriptWords(ctx, track.ID); err != nil {
		return fmt.Errorf("delete old word timings: %w", err)
	}
	for position, word := range transcript.Words {
		if err := qtx.InsertAudioTranscriptWord(ctx, db.InsertAudioTranscriptWordParams{
			TrackID: track.ID, Position: int32(position), Surface: word.Surface,
			StartMillis: int32(word.StartMilli), EndMillis: int32(word.EndMilli),
			Confidence: word.Confidence, Speaker: int32(word.Speaker),
		}); err != nil {
			return fmt.Errorf("store transcript word %d: %w", position, err)
		}
	}
	if askLanguage {
		if err := qtx.SetTextLanguageConfirmationPending(ctx, db.SetTextLanguageConfirmationPendingParams{
			ID: id, DetectedLanguage: pgtype.Text{String: languageGuess, Valid: languageGuess != ""},
			DetectedLanguageCandidates: candidateLanguages,
		}); err != nil {
			return fmt.Errorf("mark language confirmation pending: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit diarized transcript: %w", err)
	}
	transcriptPersistDurationMS := logStage("transcript_persist", transcriptPersistStartedAt)
	h.captureRehome(row, rehomedFrom, "audio")

	slog.Info("text worker: diarized audio transcription complete", "text_id", row.ID.String(), "video_id", videoID, "provider", transcript.Provider, "turns", len(transcript.Turns))
	storeWaveform := func() error {
		peaks, hz, err := computeWaveformPeaks(ctx, audio.Path)
		if err != nil {
			return err
		}
		return h.queries.SetTextAudioTrackWaveform(ctx, db.SetTextAudioTrackWaveformParams{
			ID:             track.ID,
			WaveformPeaks:  peaks,
			WaveformPeakHz: pgtype.Int4{Int32: hz, Valid: true},
		})
	}
	if h.preparing {
		waveformStartedAt := time.Now()
		if err := storeWaveform(); err != nil {
			return fmt.Errorf("prepare video waveform: %w", err)
		}
		logStage("waveform_generate_and_persist", waveformStartedAt)
		return nil
	}
	if !askLanguage {
		if err := jobs.Enqueue(ctx, h.jobsClient, jobs.TypeFormatTranscript, row.ID.String(), asynq.MaxRetry(6)); err != nil {
			return fmt.Errorf("enqueue deterministic format for diarized transcript %q: %w", id, err)
		}
	}
	h.analytics.CaptureOnce(row.UserID.String(), "video transcription completed", row.ID.String(), map[string]any{
		"text_id": row.ID.String(), "language": row.Language,
		"target_language": row.TargetLanguage, "provider": transcript.Provider,
		"model": transcript.Model, "turn_count": len(transcript.Turns), "word_count": len(transcript.Words),
		"youtube_audio_download_ms": downloadDurationMS, "r2_audio_store_ms": r2StoreDurationMS,
		"audio_asset_persist_ms": assetPersistDurationMS, "r2_audio_presign_ms": presignDurationMS,
		"transcription_ms": transcribeDurationMS, "transcript_persist_ms": transcriptPersistDurationMS,
		"transcript_pipeline_ms":      time.Since(pipelineStartedAt).Milliseconds(),
		"time_to_transcript_ready_ms": time.Since(row.CreatedAt.Time).Milliseconds(),
	})

	// The transcript is committed and its formatting job is runnable before
	// this best-effort full-file decode begins. Keeping the local file alive
	// until it finishes avoids another R2 download, while removing waveform
	// generation from the path to visible, interactive text.
	waveformStartedAt := time.Now()
	if err := storeWaveform(); err != nil {
		slog.Warn("text worker: waveform unavailable; Listen card will show a flat bar row", "text_id", row.ID.String(), "err", err)
	}
	logStage("waveform_generate_and_persist", waveformStartedAt)
	return nil
}

func (h *Handlers) persistAudioAsset(ctx context.Context, textID pgtype.UUID, language string, stored *media.StoredObject) (*db.TextAudioTrack, error) {
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin persist audio asset tx: %w", err)
	}
	defer tx.Rollback(ctx)
	qtx := h.queries.WithTx(tx)
	asset, err := qtx.CreateAudioAsset(ctx, db.CreateAudioAssetParams{
		StorageProvider: "r2", StorageKey: stored.Key, ContentType: stored.ContentType,
		ByteSize: stored.ByteSize, Sha256: stored.SHA256,
	})
	if err != nil {
		return nil, fmt.Errorf("create audio asset: %w", err)
	}
	track, err := qtx.CreateTextAudioTrack(ctx, db.CreateTextAudioTrackParams{
		TextID: textID, AudioAssetID: asset.ID, Language: language,
	})
	if err != nil {
		return nil, fmt.Errorf("create audio track: %w", err)
	}
	if err := qtx.MarkTextAudioDownloaded(ctx, textID); err != nil {
		return nil, fmt.Errorf("mark audio persisted: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit persisted audio asset: %w", err)
	}
	return track, nil
}

// HandleFormatTranscript reformats the raw YouTube transcript and then hands
// off to analysis. Formatting remains best-effort: if the LLM is unavailable,
// the raw transcript is retained, the phase is marked complete, and analysis
// still proceeds rather than forcing the user to wait for a prettier transcript.
func (h *Handlers) HandleFormatTranscript(ctx context.Context, t *asynq.Task) error {
	startedAt := time.Now()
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
	slog.Info("text worker: video processing stage complete", "text_id", row.ID.String(), "stage", "transcript_format", "duration_ms", time.Since(startedAt).Milliseconds(), "processing_elapsed_ms", time.Since(row.CreatedAt.Time).Milliseconds())
	return nil
}

const maxParagraphWords = 90
const maxParagraphSentences = 4

// formatDiarizedTurns adds only paragraph boundaries. It never changes words,
// timestamps, or speaker assignments; speaker changes always start a block,
// and long monologues split on sentence endings before becoming unwieldy.
func formatDiarizedTurns(turns []*db.TextTranscriptTurn) string {
	paragraphs := make([]string, 0, len(turns))
	var speakerText strings.Builder
	var speaker int32
	flushSpeaker := func() {
		paragraphs = append(paragraphs, splitTurnIntoParagraphs(speakerText.String())...)
		speakerText.Reset()
	}

	for _, turn := range turns {
		content := strings.TrimSpace(turn.Content)
		if content == "" {
			continue
		}
		if speakerText.Len() > 0 && turn.Speaker != speaker {
			flushSpeaker()
		}
		if speakerText.Len() > 0 {
			speakerText.WriteByte(' ')
		}
		speakerText.WriteString(content)
		speaker = turn.Speaker
	}
	flushSpeaker()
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
		endsSentence := strings.HasSuffix(word, ".") || strings.HasSuffix(word, "!") || strings.HasSuffix(word, "?")
		if endsSentence {
			sentenceCount++
		}
		// The word limit is a soft limit: only split after a complete sentence.
		// A single sentence may therefore exceed maxParagraphWords, but it will
		// never be cut in half just to meet the target paragraph size.
		if endsSentence && (i+1-start >= maxParagraphWords || sentenceCount >= maxParagraphSentences) {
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
	analysisStartedAt := time.Now()
	id, err := unmarshalPayload(t)
	if err != nil {
		return err
	}

	row, err := h.queries.GetTextByID(ctx, id)
	if err != nil {
		return fmt.Errorf("get text %q: %w", id, err)
	}

	analyzerStartedAt := time.Now()
	resp, err := h.analyzer.Analyze(ctx, row.Content, row.Language)
	if err != nil {
		return fmt.Errorf("analyze %q: %w", id, err)
	}
	if strings.TrimSpace(row.Content) != "" && len(resp.Tokens) == 0 {
		return fmt.Errorf("analyze %q: analyzer returned no tokens for non-empty content", id)
	}
	analyzerDurationMS := time.Since(analyzerStartedAt).Milliseconds()

	frequencyLookupStartedAt := time.Now()
	frequencies, ranks, err := h.lookupFrequencies(ctx, row.Language, resp.Tokens)
	if err != nil {
		return fmt.Errorf("get lexeme frequencies for %q: %w", id, err)
	}
	frequencyLookupDurationMS := time.Since(frequencyLookupStartedAt).Milliseconds()

	senseLookupStartedAt := time.Now()
	senses, err := h.lookupSenses(ctx, row.Language, row.TargetLanguage, resp.Tokens)
	if err != nil {
		return fmt.Errorf("get lemma senses for %q: %w", id, err)
	}
	senseLookupDurationMS := time.Since(senseLookupStartedAt).Milliseconds()

	analysisPersistStartedAt := time.Now()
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
		} else if group, ok := senses.lookup(strings.ToLower(tok.Lemma), tok.Pos); ok {
			// One branch over whichever list the contextual pass will offer --
			// the dictionary's senses, or the provisional ones an earlier text
			// generated for a lexeme the dictionary misses. Sharing offered()
			// with needsLLM is what keeps the two stages from disagreeing
			// about which tokens are still open.
			offered, ids := group.offered()
			if len(offered) > 0 {
				translation = offered[0]
				// A one-sense lexeme is safe immediately. An ambiguous
				// occurrence keeps its UI gloss while its canonical sense id
				// remains NULL until the contextual translator chooses a rank.
				if len(offered) == 1 {
					lexemeSenseID = ids[0]
				} else {
					altTranslations = offered[1:]
				}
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
	analysisPersistDurationMS := time.Since(analysisPersistStartedAt).Milliseconds()
	analysisDurationMS := time.Since(analysisStartedAt).Milliseconds()

	slog.Info("text worker: analysis complete", "text_id", row.ID.String(), "token_count", len(resp.Tokens), "duration_ms", analysisDurationMS, "analyzer_rpc_ms", analyzerDurationMS, "frequency_lookup_ms", frequencyLookupDurationMS, "sense_lookup_ms", senseLookupDurationMS, "persist_ms", analysisPersistDurationMS)
	if row.Source == "youtube" {
		properties := map[string]any{
			"text_id": row.ID.String(), "language": row.Language,
			"target_language": row.TargetLanguage, "token_count": len(resp.Tokens),
			"processing_duration_ms": time.Since(row.CreatedAt.Time).Milliseconds(),
			"transcript_source":      row.TranscriptSource.String,
			"analysis_handler_ms":    analysisDurationMS,
			"analyzer_rpc_ms":        analyzerDurationMS,
			"frequency_lookup_ms":    frequencyLookupDurationMS,
			"sense_lookup_ms":        senseLookupDurationMS,
			"analysis_persist_ms":    analysisPersistDurationMS,
		}
		if row.TranscribedAt.Valid && row.TranscriptFormattedAt.Valid {
			properties["transcript_to_format_ms"] = row.TranscriptFormattedAt.Time.Sub(row.TranscribedAt.Time).Milliseconds()
			properties["format_to_interactive_ms"] = time.Since(row.TranscriptFormattedAt.Time).Milliseconds()
		}
		h.analytics.CaptureOnce(row.UserID.String(), "video processing completed", row.ID.String(), properties)
	}

	if h.preparing {
		return nil
	}
	if err := jobs.Enqueue(ctx, h.jobsClient, jobs.TypeTranslateText, row.ID.String(), asynq.MaxRetry(6)); err != nil {
		// Non-fatal: matching the convention that enqueue failure never
		// fails the job it follows. A text stuck at analyzed_at set /
		// translated_at never set is a visible-in-the-UI degradation
		// (tokens show, lemma fallback covers it) -- rare, since this is
		// only the enqueue call failing (e.g. Redis blip), not the
		// translation job itself, which gets its own long retry budget.
		slog.Error("text worker: failed to enqueue translate job", "text_id", row.ID.String(), "err", err)
	}
	if err := jobs.Enqueue(ctx, h.jobsClient, jobs.TypeAlignTextAudio, row.ID.String(), asynq.MaxRetry(6)); err != nil {
		// Alignment enriches playback only; analysis remains usable if Redis is
		// briefly unavailable while scheduling this follow-up task.
		slog.Error("text worker: failed to enqueue audio alignment", "text_id", row.ID.String(), "err", err)
	}

	return nil
}

// HandleAlignTextAudio maps provider word timing evidence onto the freshly
// written linguistic tokens. It is safe to retry: the track's prior timing
// rows are replaced atomically in the same transaction.
//
// audio_aligned_at is set whenever alignment is finished with, including a
// text with no audio and a final failed retry, since the reading view polls
// until it is set. Like translation, a final failure is an enrichment miss
// (transcript sync stays off) rather than a dead task.
func (h *Handlers) HandleAlignTextAudio(ctx context.Context, t *asynq.Task) error {
	id, err := unmarshalPayload(t)
	if err != nil {
		return err
	}
	if err := h.alignTextAudio(ctx, id); err != nil {
		retried, hasRetried := asynq.GetRetryCount(ctx)
		maxRetry, hasMaxRetry := asynq.GetMaxRetry(ctx)
		// Outside the queue (Prepare) there is no retry budget; surface it.
		if !hasRetried || !hasMaxRetry || retried < maxRetry {
			return err
		}
		slog.Error("text worker: audio alignment failed after final retry, continuing without timings", "text_id", id.String(), "err", err)
		if err := h.queries.MarkTextAudioAligned(ctx, id); err != nil {
			return fmt.Errorf("mark text audio aligned %q: %w", id, err)
		}
	}
	// Alignment is finished with either way; if translation already is too,
	// this is the stage that completes the inputs to the excerpt plan.
	h.enqueuePlanExcerpts(ctx, id)
	return nil
}

// HandlePlanExcerpts is the last pipeline stage: it freezes the video's
// practice excerpts once both translation (sentence splits) and alignment
// (audio timings) are done. Translation and alignment run in parallel and
// each enqueues this task, so it no-ops until the second one lands, and after
// the plan exists. An empty plan is still a plan (excerpts_planned_at is set).
func (h *Handlers) HandlePlanExcerpts(ctx context.Context, t *asynq.Task) error {
	id, err := unmarshalPayload(t)
	if err != nil {
		return err
	}
	planned, err := videopractice.PlanExcerpts(ctx, h.pool, id)
	if err != nil {
		return fmt.Errorf("plan excerpts %q: %w", id, err)
	}
	if planned {
		slog.Info("text worker: excerpt plan written", "text_id", id.String())
	}
	return nil
}

// enqueuePlanExcerpts schedules the plan task. Failure to enqueue never fails
// the stage it follows; the text just stays on the excerpts step until the
// plan_excerpts seed command (or a re-run of a stage) plans it.
func (h *Handlers) enqueuePlanExcerpts(ctx context.Context, id pgtype.UUID) {
	if h.preparing || h.jobsClient == nil {
		return
	}
	if err := jobs.Enqueue(ctx, h.jobsClient, jobs.TypePlanExcerpts, id.String(), asynq.MaxRetry(6)); err != nil {
		slog.Error("text worker: failed to enqueue excerpt plan", "text_id", id.String(), "err", err)
	}
}

func (h *Handlers) alignTextAudio(ctx context.Context, id pgtype.UUID) error {
	track, err := h.queries.GetTextAudioTrack(ctx, id)
	if err != nil {
		// Pasted text and caption-fallback YouTube rows simply have no audio.
		if errors.Is(err, pgx.ErrNoRows) {
			if err := h.queries.MarkTextAudioAligned(ctx, id); err != nil {
				return fmt.Errorf("mark text audio aligned %q: %w", id, err)
			}
			return nil
		}
		return fmt.Errorf("get text audio track: %w", err)
	}
	tokens, err := h.queries.GetTextTokens(ctx, id)
	if err != nil {
		return fmt.Errorf("get text tokens: %w", err)
	}
	words, err := h.queries.GetAudioTranscriptWords(ctx, track.ID)
	if err != nil {
		return fmt.Errorf("get transcript word timings: %w", err)
	}
	timings := alignTranscriptWords(tokens, words)
	if len(timings) == 0 {
		return fmt.Errorf("no audio word timings aligned for text %q", id)
	}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin audio alignment tx: %w", err)
	}
	defer tx.Rollback(ctx)
	qtx := h.queries.WithTx(tx)
	if err := qtx.DeleteTextTokenAudioTimingsForTrack(ctx, track.ID); err != nil {
		return fmt.Errorf("delete previous token timings: %w", err)
	}
	for _, timing := range timings {
		if err := qtx.InsertTextTokenAudioTiming(ctx, db.InsertTextTokenAudioTimingParams{
			TrackID: track.ID, TextTokenID: timing.TokenID, StartMillis: timing.StartMillis,
			EndMillis: timing.EndMillis, Confidence: timing.Confidence,
		}); err != nil {
			return fmt.Errorf("insert token timing: %w", err)
		}
	}
	if err := qtx.MarkTextAudioAligned(ctx, id); err != nil {
		return fmt.Errorf("mark text audio aligned %q: %w", id, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit audio alignment: %w", err)
	}
	slog.Info("text worker: audio alignment complete", "text_id", id.String(), "aligned_tokens", len(timings))
	return nil
}

// HandleTranslate backfills contextual translations onto tokens already
// written by HandleAnalyze and persists natural translations of the source
// sentences. Both forms feed reading and practice features, so a failure gets
// the same MaxRetry budget as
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

	// Full-document jobs also produce sentence-aligned translations. A
	// token-specific enrichment job must not replace the document's sentence
	// records: it exists only to fill one saved word's missing sense.
	var translatedSentenceSpans []sentenceSpan
	sentenceTranslationsReady := false
	if tokenPosition == nil {
		spans := buildSentenceSpans(row.Content, tokens)
		results, sentenceErr := h.translator.TranslateSentences(
			ctx, sentenceTranslationInputs(spans), row.Language, targetLang,
		)
		if sentenceErr != nil {
			retried, _ := asynq.GetRetryCount(ctx)
			maxRetry, _ := asynq.GetMaxRetry(ctx)
			if retried < maxRetry {
				return fmt.Errorf("translate sentences for %q: %w", id, sentenceErr)
			}
			slog.Error("text worker: sentence translation failed after final retry, continuing without sentence translations",
				"text_id", row.ID.String(), "err", sentenceErr)
		} else {
			translatedSentenceSpans = applySentenceTranslations(spans, results)
			sentenceTranslationsReady = true
		}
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
	senses, err := h.lookupSenses(ctx, row.Language, row.TargetLanguage, analyzerTokens)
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
			// An empty list routes the token to the generative batch; a
			// non-empty one to the cheaper "pick a rank" batch, whether those
			// senses came from the dictionary or from an earlier text.
			offered, _ := group.offered()
			options := make([]DictionarySense, len(offered))
			for i, gloss := range offered {
				options[i] = DictionarySense{Rank: int32(i + 1), Translation: gloss}
			}
			needsLLMTokens = append(needsLLMTokens, TranslateToken{
				Position: tok.Position,
				Surface:  tok.Surface,
				Lemma:    tok.Lemma,
				Pos:      tok.Pos,
				Senses:   options,
				Context:  translationContext(row.Content, tok.StartOffset, tok.EndOffset),
			})
		}
	}

	byPosition := make(map[int32]*db.TextToken, len(tokens))
	for _, tok := range tokens {
		byPosition[tok.Position] = tok
	}

	// Each batch is persisted and committed as it lands rather than being
	// held until the whole document is done. The reading view polls GetText
	// and re-renders from whatever tokens carry, so glosses resolve from the
	// top of the passage downward instead of every placeholder flipping at
	// once minutes later. translated_at is still only set at the end, so
	// "translated" remains an all-or-nothing signal for everything that
	// gates on it.
	var persistErr error
	onChunk := func(chunk map[int32]TokenTranslation) {
		if persistErr != nil {
			return
		}
		if err := h.persistTranslations(ctx, id, row.TargetLanguage, byPosition, senses, chunk); err != nil {
			persistErr = err
		}
	}

	translations := map[int32]TokenTranslation{}
	if len(needsLLMTokens) == 0 {
		slog.Info("text worker: no tokens need an LLM call, skipping translation", "text_id", row.ID.String())
	} else if translations, err = h.translator.Translate(ctx, row.Content, needsLLMTokens, row.Language, targetLang, onChunk); err != nil {
		retried, _ := asynq.GetRetryCount(ctx)
		maxRetry, _ := asynq.GetMaxRetry(ctx)
		if retried < maxRetry {
			return fmt.Errorf("translate %q: %w", id, err)
		}
		slog.Error("text worker: translation failed after final retry, continuing without translations", "text_id", row.ID.String(), "err", err)
		translations = map[int32]TokenTranslation{}
	}
	// A write failure is the job's failure, not a degradable enrichment miss
	// like a refused API call -- retrying re-runs the batches that did not
	// land. The batches already committed stay committed and are simply
	// rewritten with identical values.
	if persistErr != nil {
		return fmt.Errorf("persist translations for %q: %w", id, persistErr)
	}

	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	qtx := h.queries.WithTx(tx)

	if tokenPosition == nil && sentenceTranslationsReady {
		sentenceJSON, err := json.Marshal(translatedSentenceSpans)
		if err != nil {
			return fmt.Errorf("marshal sentence translations for %q: %w", id, err)
		}
		if err := qtx.ReplaceTextSentenceTranslations(ctx, db.ReplaceTextSentenceTranslationsParams{
			TextID:    id,
			Sentences: sentenceJSON,
		}); err != nil {
			return fmt.Errorf("persist sentence translations for %q: %w", id, err)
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
	properties := map[string]any{
		"text_id": row.ID.String(), "source": row.Source, "language": row.Language,
		"target_language": row.TargetLanguage, "translated_token_count": len(translations),
		"full_document": tokenPosition == nil,
	}
	if tokenPosition == nil {
		h.analytics.CaptureOnce(row.UserID.String(), "text translation completed", row.ID.String(), properties)
	} else {
		h.analytics.Capture(row.UserID.String(), "text translation completed", properties)
	}

	if tokenPosition == nil {
		h.enqueuePlanExcerpts(ctx, id)
	}

	h.captureReappearedContexts(ctx, row, tokens)

	return nil
}

// translationContext keeps the evidence needed for a contextual gloss local:
// the token's full sentence plus one neighbour on either side. This is enough
// for idioms and nearby pronouns without repeatedly sending an entire
// transcript for each translation batch. The rune cap prevents a malformed
// caption from creating an unbounded request; the target sentence itself is
// always retained by ExtractPassage.
func translationContext(content string, start, end int32) string {
	sentenceStart, sentenceEnd := vocab.SentenceBounds(content, start, end)
	_, _, passageStart, passageEnd := vocab.ExtractPassage(content, sentenceStart, sentenceEnd, vocab.PassageOptions{
		SentencesBefore: 1,
		SentencesAfter:  1,
		MaxRunes:        600,
	})
	return string([]rune(content)[passageStart:passageEnd])
}

// alternatesFor decides what a token's "also means" list should say once the
// contextual pass has run.
//
// A token that was given a list to choose from keeps that list, minus the
// sense chosen for this occurrence -- which is already the primary gloss.
// HandleAnalyze could only guess that rank 1 was primary, so it wrote ranks
// 2+; now the real answer is known. The model is never asked to restate
// alternates: doing so spent output tokens on every entry to replace curated
// glosses with generated ones, and a response that omitted the field blanked
// the list outright -- a four-sense word like "banco" lost "bank, pew, school
// of fish" the moment its contextual gloss arrived.
//
// A token with nothing on offer had its senses generated by this very call, so
// those become the alternates instead, again minus the chosen one.
func alternatesFor(tok *db.TextToken, tr TokenTranslation, senses senseIndex) []string {
	group, found := senses.lookup(strings.ToLower(tok.Lemma), tok.Pos)
	if offered, _ := group.offered(); found && len(offered) > 0 {
		// An unresolved rank means the model declined every option, so there
		// is no chosen sense to exclude and no reason to disturb the list.
		if tr.SenseRank <= 0 || int(tr.SenseRank) > len(offered) {
			return tok.AltTranslations
		}
		alts := make([]string, 0, len(offered)-1)
		for i, gloss := range offered {
			if int32(i+1) == tr.SenseRank {
				continue
			}
			alts = append(alts, gloss)
		}
		return alts
	}
	if len(tr.ProvisionalSenses) == 0 {
		return tok.AltTranslations
	}
	alts := make([]string, 0, len(tr.ProvisionalSenses))
	for _, sense := range tr.ProvisionalSenses {
		gloss := strings.TrimSpace(sense.Translation)
		if gloss == "" || sense.Rank == tr.ProvisionalSenseRank {
			continue
		}
		alts = append(alts, gloss)
	}
	return alts
}

// tokenTranslationUpdate is one element of BulkUpdateTokenTranslations' JSONB
// payload. LexemeSenseID is the empty string when unresolved -- the query
// NULLIFs it back to SQL NULL.
type tokenTranslationUpdate struct {
	Position      int32    `json:"position"`
	Translation   string   `json:"translation"`
	Alts          []string `json:"alts"`
	LexemeSenseID string   `json:"lexeme_sense_id"`
}

// persistTranslations writes one batch of contextual translations in its own
// transaction: the LLM's generated lemma senses first, then the tokens that
// reference them. The ordering is a foreign key, not a preference --
// text_tokens.lexeme_sense_id cannot point at a provisional sense row that
// does not exist yet.
//
// byPosition is indexed by token position and is mutated in place so the
// resolved sense id is visible to captureReappearedContexts, which runs after
// every batch has landed.
func (h *Handlers) persistTranslations(
	ctx context.Context,
	id pgtype.UUID,
	targetLanguage string,
	byPosition map[int32]*db.TextToken,
	senses senseIndex,
	translations map[int32]TokenTranslation,
) error {
	if len(translations) == 0 {
		return nil
	}

	// Materialize the LLM's normalized lemma-level senses before updating
	// tokens. A single provisional row is shared by every occurrence of the
	// same lexeme/rank, and the deterministic key makes Asynq retries
	// idempotent.
	provisionalByKey := make(map[string]provisionalSenseCandidate)
	for position, tr := range translations {
		tok, ok := byPosition[position]
		if !ok || !tok.LexemeID.Valid || len(tr.ProvisionalSenses) == 0 {
			continue
		}
		if group, found := senses.lookup(strings.ToLower(tok.Lemma), tok.Pos); found {
			// Only a lexeme with nothing on offer yet may create sense rows.
			// A model that echoes lemma_senses for a token that was given a
			// list to choose from must not be allowed to rewrite that list --
			// those rows are already referenced by saved vocabulary.
			if offered, _ := group.offered(); len(offered) > 0 {
				continue
			}
		}
		for _, candidate := range tr.ProvisionalSenses {
			if candidate.Rank <= 0 || strings.TrimSpace(candidate.Translation) == "" {
				continue
			}
			key := fmt.Sprintf("llm:%s:%s:%d", tok.LexemeID.String(), targetLanguage, candidate.Rank)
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
	provisionalSenseIDs := make(map[pgtype.UUID]map[int32]pgtype.UUID)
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
			LexemeIds:      lexemeIDs,
			TargetLanguage: targetLanguage,
			SenseKeys:      senseKeys,
			SenseRanks:     senseRanks,
			Translations:   translationsForSense,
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

	updates := make([]tokenTranslationUpdate, 0, len(translations))
	for position, tr := range translations {
		tok, ok := byPosition[position]
		if !ok {
			continue
		}
		alts := alternatesFor(tok, tr, senses)
		if alts == nil {
			alts = []string{}
		}
		lexemeSenseID := senseIDForRank(senses, tok, tr.SenseRank)
		if !lexemeSenseID.Valid && tr.ProvisionalSenseRank > 0 && tok.LexemeID.Valid {
			lexemeSenseID = provisionalSenseIDs[tok.LexemeID][tr.ProvisionalSenseRank]
		}
		// Keep the in-memory token aligned with the row being written so
		// passive reappearance capture, which runs once every batch has
		// landed, records the resolved sense and gloss rather than the
		// dictionary defaults HandleAnalyze wrote.
		tok.LexemeSenseID = lexemeSenseID
		tok.Translation = tr.Primary
		tok.AltTranslations = alts
		senseIDText := ""
		if lexemeSenseID.Valid {
			senseIDText = lexemeSenseID.String()
		}
		updates = append(updates, tokenTranslationUpdate{
			Position:      position,
			Translation:   tr.Primary,
			Alts:          alts,
			LexemeSenseID: senseIDText,
		})
	}

	if len(updates) > 0 {
		payload, err := json.Marshal(updates)
		if err != nil {
			return fmt.Errorf("marshal token translations for %q: %w", id, err)
		}
		if err := qtx.BulkUpdateTokenTranslations(ctx, db.BulkUpdateTokenTranslationsParams{
			TextID:  id,
			Updates: payload,
		}); err != nil {
			return fmt.Errorf("update translations for %q: %w", id, err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	return nil
}

// captureReappearedContexts auto-captures a word_contexts row for any
// already-saved lemma that reappears in this text, so recall's context
// pool keeps growing as the user reads more without requiring them to
// explicitly re-save a word every time they see it again. Best-effort:
// runs after the translation transaction commits (translations must exist
// first) and never fails the job -- mirrors this handler's existing
// tolerance for translation failures.
func (h *Handlers) captureReappearedContexts(ctx context.Context, row *db.Text, tokens []*db.TextToken) {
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
		// persistTranslations updates these in place as each batch commits,
		// so the token already carries its contextual gloss and alternates.
		translation, altTranslations := tok.Translation, tok.AltTranslations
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

// senseGroup is every sense for one (lemma, pos) pair, ordered primary-first
// (sense_rank=1 first, per GetLemmaSenses' ORDER BY).
//
// Provisional LLM senses are kept in their own fields rather than appended to
// senses: rank is an index into the dictionary list everywhere it is used --
// senseIDForRank maps the model's answer back through it, and HandleAnalyze
// fills alt_translations from its tail -- so mixing the two sources into one
// slice would silently shift both. A dictionary refresh retires older LLM
// senses, so GetLemmaSenses returns only one active source per lexeme.
type senseGroup struct {
	senses []string
	ids    []pgtype.UUID

	provisional    []string // LLM-generated, only ever set when senses is empty
	provisionalIDs []pgtype.UUID
}

// offered is the sense list actually presented to the contextual resolver,
// with the ids the returned rank maps back to.
//
// The dictionary comes first when it has anything to say. Otherwise the
// provisional senses an earlier text already generated for this lexeme stand
// in for it: having the model choose among them is both far cheaper than
// regenerating (a choice is three short fields; a generation is up to three
// more senses) and the only way the stored inventory stays stable, since a
// regenerated sense would overwrite the meaning that existing text_tokens,
// word_contexts and user_words rows already point at.
func (g senseGroup) offered() ([]string, []pgtype.UUID) {
	if len(g.senses) > 0 {
		return g.senses, g.ids
	}
	return g.provisional, g.provisionalIDs
}

type provisionalSenseCandidate struct {
	LexemeID  pgtype.UUID
	SenseKey  string
	SenseRank int32
	Gloss     string
}

// needsLLM reports whether a (lemma, pos) pair's translation can't be settled
// without a contextual call.
//
// Exactly one offered sense is the only case that can be: there is nothing to
// choose between, so the answer is already known. Two or more means the
// occurrence has to be disambiguated from its sentence, and zero means nothing
// exists for this lexeme yet and the senses themselves have to be generated.
// Which of those two the caller does is decided by whether it has senses to
// send, so this single predicate covers both.
func (g senseGroup) needsLLM() bool {
	offered, _ := g.offered()
	return len(offered) != 1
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
	if !ok {
		return pgtype.UUID{}
	}
	// The rank indexes whatever list was sent, which for a lexeme the
	// dictionary does not cover is its provisional senses.
	_, ids := group.offered()
	if int(rank) > len(ids) {
		return pgtype.UUID{}
	}
	return ids[rank-1]
}

// lookupSenses batches a dictionary sense lookup for every distinct lemma
// across tokens, grouped by (lemma, pos). Shared by HandleAnalyze (to fill
// the instant default translation) and HandleTranslate (to decide which
// tokens are worth an LLM call) so the two stages can never disagree about
// what counts as ambiguous.
func (h *Handlers) lookupSenses(ctx context.Context, language, targetLanguage string, tokens []*analyzerv1.AnalyzerToken) (senseIndex, error) {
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
		Language:       language,
		TargetLanguage: targetLanguage,
		Lemmas:         lemmas,
	})
	if err != nil {
		return nil, fmt.Errorf("get lemma senses: %w", err)
	}
	for _, r := range rows {
		key := lemmaPosKey{lemma: r.Lemma, pos: r.Pos}
		g := groups[key]
		if r.Source == "llm" {
			g.provisional = append(g.provisional, r.Translation)
			g.provisionalIDs = append(g.provisionalIDs, r.LexemeSenseID)
		} else {
			g.senses = append(g.senses, r.Translation)
			g.ids = append(g.ids, r.LexemeSenseID)
		}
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
