// Package jobs is the shared Asynq plumbing for every background task in
// the text pipeline (analyze, translate, fetch-transcript, and any future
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
	TypeAnalyzeText     = "text:analyze"
	TypeTranslateText   = "text:translate"
	TypeFetchTranscript = "text:fetch_transcript"
)

// TextPayload is the task payload shared by every text-pipeline job -- each
// stage re-loads the text row by ID rather than passing content through the
// queue, so the row in Postgres stays the single source of truth.
type TextPayload struct {
	TextID string `json:"text_id"`
}

func NewClient(r asynq.RedisConnOpt) *asynq.Client {
	return asynq.NewClient(r)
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

// NewServerConfig returns the shared asynq.Config for the worker process.
// Asynq's default RetryDelayFunc (exponential backoff with jitter) is used
// as-is -- no per-deployment tuning needed yet.
func NewServerConfig() asynq.Config {
	return asynq.Config{
		Concurrency: 10,
		Queues: map[string]int{
			"default": 1,
		},
	}
}
