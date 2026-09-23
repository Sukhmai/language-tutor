// Package jobs is the shared Asynq plumbing for every background task in
// the text pipeline (fetch, format, analyze, translate, and any future
// job type). Centralizing task-type names and the payload shape here keeps
// retry/backoff/DLQ behavior consistent instead of each stage growing its
// own ad hoc "log and drop on failure" handling.
package jobs

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hibiken/asynq"
)

const (
	TypeAnalyzeText               = "text:analyze"
	TypeTranslateText             = "text:translate"
	TypeFetchTranscript           = "text:fetch_transcript"
	TypeFormatTranscript          = "text:format_transcript"
	TypeAlignTextAudio            = "audio:align_text_tokens"
	TypeScoreShadowProsody        = "audio:score_shadow_prosody"
	TypeGenerateLemmaSenses       = "vocab:generate_lemma_senses"
	TypeBackfillProbeWordContexts = "vocab:backfill_probe_word_contexts"
	TypeGradeProduction           = "practice:grade_production"
	TypeGenerateTriviaInventory   = "trivia:generate_inventory"
)

// TextPayload is the task payload shared by every text-pipeline job -- each
// stage re-loads the text row by ID rather than passing content through the
// queue, so the row in Postgres stays the single source of truth.
type TextPayload struct {
	TextID        string `json:"text_id"`
	TokenPosition *int32 `json:"token_position,omitempty"`
}

// LemmaSenseGenerationPayload requests normalized, context-free senses for
// lexemes that currently have none -- e.g. probe-seeded lexemes whose POS
// the offline dictionary never covered. There is no text_id here: the
// worker re-loads lemma/pos from Postgres by lexeme id rather than trusting
// client-supplied strings, the same "row is the source of truth" convention
// as TextPayload.
type LemmaSenseGenerationPayload struct {
	Language  string   `json:"language"`
	LexemeIDs []string `json:"lexeme_ids"`
}

// ProbeContextBackfillPayload requests a linear-time context backfill for
// words a vocab probe just seeded via SeedProvisionalKnownWords. The
// lexeme_id -> user_word_id pairing travels in the payload (as two
// index-aligned slices) because it's the RETURNING result of an
// already-committed ON CONFLICT DO NOTHING insert, not re-derivable from a
// stable lookup the way LemmaSenseGenerationPayload's lexeme_ids are.
type ProbeContextBackfillPayload struct {
	UserID      string   `json:"user_id"`
	Language    string   `json:"language"`
	LexemeIDs   []string `json:"lexeme_ids"`
	UserWordIDs []string `json:"user_word_ids"`
}

// ShadowProsodyPayload names one pronunciation_attempts row. Like
// LemmaSenseGenerationPayload it carries no denormalized data -- the worker
// re-loads the attempt, its scores, and its transient audio key from Postgres.
type ShadowProsodyPayload struct {
	AttemptID string `json:"attempt_id"`
}

// ProductionAttemptPayload names one durable learner-composition attempt.
// The worker reloads every grading input from Postgres.
type ProductionAttemptPayload struct {
	AttemptID string `json:"attempt_id"`
}

type TriviaGenerationPayload struct {
	BatchID string `json:"batch_id"`
}

func EnqueueTriviaGeneration(ctx context.Context, client *asynq.Client, batchID string, opts ...asynq.Option) error {
	payload, err := json.Marshal(TriviaGenerationPayload{BatchID: batchID})
	if err != nil {
		return fmt.Errorf("jobs: marshal trivia generation payload: %w", err)
	}
	if _, err = client.EnqueueContext(ctx, asynq.NewTask(TypeGenerateTriviaInventory, payload), opts...); err != nil {
		return fmt.Errorf("jobs: enqueue %s: %w", TypeGenerateTriviaInventory, err)
	}
	return nil
}

func NewClient(r asynq.RedisConnOpt) *asynq.Client {
	return asynq.NewClient(r)
}

// EnqueueShadowProsody marshals a ShadowProsodyPayload and pushes it as
// TypeScoreShadowProsody. Enqueued fire-and-forget by AssessShadowing once the
// segmental scores are already persisted, so a failure here only costs the
// prosody half of the result.
func EnqueueShadowProsody(ctx context.Context, client *asynq.Client, attemptID string, opts ...asynq.Option) error {
	payload, err := json.Marshal(ShadowProsodyPayload{AttemptID: attemptID})
	if err != nil {
		return fmt.Errorf("jobs: marshal shadow prosody payload: %w", err)
	}
	if _, err := client.EnqueueContext(ctx, asynq.NewTask(TypeScoreShadowProsody, payload), opts...); err != nil {
		return fmt.Errorf("jobs: enqueue %s: %w", TypeScoreShadowProsody, err)
	}
	return nil
}

func EnqueueProductionGrade(ctx context.Context, client *asynq.Client, attemptID string, opts ...asynq.Option) error {
	payload, err := json.Marshal(ProductionAttemptPayload{AttemptID: attemptID})
	if err != nil {
		return fmt.Errorf("jobs: marshal production attempt payload: %w", err)
	}
	if _, err := client.EnqueueContext(ctx, asynq.NewTask(TypeGradeProduction, payload), opts...); err != nil {
		return fmt.Errorf("jobs: enqueue %s: %w", TypeGradeProduction, err)
	}
	return nil
}

// Enqueue marshals a TextPayload and pushes it as taskType. Retry/timeout
// behavior is passed in by the caller (via opts) rather than hardcoded here,
// since each stage tunes its own budget -- see the enqueue call sites in
// internal/text.
func Enqueue(ctx context.Context, client *asynq.Client, taskType, textID string, opts ...asynq.Option) error {
	payload, err := json.Marshal(TextPayload{TextID: textID})
	if err != nil {
		return fmt.Errorf("jobs: marshal payload: %w", err)
	}
	if _, err := client.EnqueueContext(ctx, asynq.NewTask(taskType, payload), opts...); err != nil {
		return fmt.Errorf("jobs: enqueue %s: %w", taskType, err)
	}
	return nil
}

// EnqueueToken marshals a token-scoped text task. It is used when a learner
// saves a word from a text whose document-wide translation already completed:
// only that occurrence needs sense enrichment, not a second LLM pass over the
// entire document.
func EnqueueToken(ctx context.Context, client *asynq.Client, taskType, textID string, tokenPosition int32, opts ...asynq.Option) error {
	payload, err := json.Marshal(TextPayload{TextID: textID, TokenPosition: &tokenPosition})
	if err != nil {
		return fmt.Errorf("jobs: marshal token payload: %w", err)
	}
	if _, err := client.EnqueueContext(ctx, asynq.NewTask(taskType, payload), opts...); err != nil {
		return fmt.Errorf("jobs: enqueue %s: %w", taskType, err)
	}
	return nil
}

// EnqueueLemmaSenseGeneration marshals a LemmaSenseGenerationPayload and
// pushes it as TypeGenerateLemmaSenses. Used when a probe seeds lexemes that
// have no dictionary or LLM sense yet, so their display translation can be
// filled in without waiting for the word to turn up in a submitted text.
func EnqueueLemmaSenseGeneration(ctx context.Context, client *asynq.Client, language string, lexemeIDs []string, opts ...asynq.Option) error {
	payload, err := json.Marshal(LemmaSenseGenerationPayload{Language: language, LexemeIDs: lexemeIDs})
	if err != nil {
		return fmt.Errorf("jobs: marshal lemma sense generation payload: %w", err)
	}
	if _, err := client.EnqueueContext(ctx, asynq.NewTask(TypeGenerateLemmaSenses, payload), opts...); err != nil {
		return fmt.Errorf("jobs: enqueue %s: %w", TypeGenerateLemmaSenses, err)
	}
	return nil
}

// EnqueueProbeWordContextBackfill marshals a ProbeContextBackfillPayload and
// pushes it as TypeBackfillProbeWordContexts. Used after a probe bulk-seeds
// words, so any that already appear in the user's analyzed texts pick up a
// real example-sentence context instead of waiting to be met again later.
func EnqueueProbeWordContextBackfill(ctx context.Context, client *asynq.Client, userID, language string, lexemeIDs, userWordIDs []string, opts ...asynq.Option) error {
	payload, err := json.Marshal(ProbeContextBackfillPayload{
		UserID: userID, Language: language, LexemeIDs: lexemeIDs, UserWordIDs: userWordIDs,
	})
	if err != nil {
		return fmt.Errorf("jobs: marshal probe context backfill payload: %w", err)
	}
	if _, err := client.EnqueueContext(ctx, asynq.NewTask(TypeBackfillProbeWordContexts, payload), opts...); err != nil {
		return fmt.Errorf("jobs: enqueue %s: %w", TypeBackfillProbeWordContexts, err)
	}
	return nil
}

// NewServerConfig returns the shared asynq.Config for the worker process.
// Asynq's default RetryDelayFunc (exponential-ish backoff with jitter) is
// used as-is -- at the MaxRetry counts the text-pipeline stages use (see the
// asynq.MaxRetry options passed at each Enqueue call site in internal/text),
// it already spans tens of minutes, comparable to a hand-rolled schedule.
func NewServerConfig() asynq.Config {
	return asynq.Config{
		Concurrency: 10,
		Queues: map[string]int{
			"default": 10,
			"trivia":  1,
		},
	}
}
