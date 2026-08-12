package text

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/redis/go-redis/v9"
)

const analyzeQueueKey = "text:analyze"

// AnalyzeJob is the message pushed onto the Redis queue when a text row is
// created and has not yet been analyzed.
type AnalyzeJob struct {
	TextID string `json:"text_id"`
}

// Enqueue pushes an analyze job onto the Redis queue.
func Enqueue(ctx context.Context, rdb *redis.Client, textID string) error {
	job := AnalyzeJob{TextID: textID}
	payload, err := json.Marshal(job)
	if err != nil {
		return fmt.Errorf("text: marshal analyze job: %w", err)
	}
	return rdb.LPush(ctx, analyzeQueueKey, payload).Err()
}
