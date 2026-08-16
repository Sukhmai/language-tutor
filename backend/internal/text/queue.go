package text

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/redis/go-redis/v9"
	"github.com/sukhmai/language-tutor/internal/db"
)

const (
	analyzeQueueKey   = "text:analyze"
	translateQueueKey = "text:translate"
)

// AnalyzeJob is the message pushed onto the Redis queue when a text row is
// created and has not yet been analyzed, or has been analyzed and now
// needs translation. Both queues share this payload shape.
type AnalyzeJob struct {
	TextID string `json:"text_id"`
}

// Enqueue pushes an analyze job onto the Redis analyze queue.
func Enqueue(ctx context.Context, rdb *redis.Client, textID string) error {
	job := AnalyzeJob{TextID: textID}
	payload, err := json.Marshal(job)
	if err != nil {
		return fmt.Errorf("text: marshal analyze job: %w", err)
	}
	return rdb.LPush(ctx, analyzeQueueKey, payload).Err()
}

// SubmitAndEnqueue inserts a new texts row and fires a non-blocking analyze
// job for it. Shared by TextHandler.SubmitText (source "paste") and
// ChatHandler.SendMessage (source "chat") so the "insert row, enqueue,
// enqueue failure never fails the request" invariant lives in one place.
func SubmitAndEnqueue(ctx context.Context, queries *db.Queries, rdb *redis.Client, params db.CreateTextParams) (*db.Text, error) {
	row, err := queries.CreateText(ctx, params)
	if err != nil {
		return nil, err
	}
	_ = Enqueue(ctx, rdb, row.ID.String())
	return row, nil
}

// EnqueueTranslate pushes a translate job onto the Redis translate queue.
func EnqueueTranslate(ctx context.Context, rdb *redis.Client, textID string) error {
	job := AnalyzeJob{TextID: textID}
	payload, err := json.Marshal(job)
	if err != nil {
		return fmt.Errorf("text: marshal translate job: %w", err)
	}
	return rdb.LPush(ctx, translateQueueKey, payload).Err()
}
