// requeue_text re-runs a text's source-fetch pipeline. It is intentionally a
// small operational command rather than a DB mutation: the worker remains the
// only component that downloads media, transcribes, and writes analysis data.
package main

import (
	"context"
	"log"
	"os"

	"github.com/hibiken/asynq"
	"github.com/joho/godotenv"
	"github.com/sukhmai/language-tutor/internal/jobs"
)

func main() {
	_ = godotenv.Load()
	if len(os.Args) != 2 {
		log.Fatal("usage: requeue_text <text-id>")
	}
	redisURL := os.Getenv("REDIS_URL")
	if redisURL == "" {
		redisURL = "redis://localhost:6379"
	}
	redisConnOpt, err := asynq.ParseRedisURI(redisURL)
	if err != nil {
		log.Fatalf("redis: %v", err)
	}
	client := jobs.NewClient(redisConnOpt)
	defer client.Close()
	if err := jobs.Enqueue(context.Background(), client, jobs.TypeFetchTranscript, os.Args[1], asynq.MaxRetry(6)); err != nil {
		log.Fatalf("enqueue fetch transcript: %v", err)
	}
	log.Printf("requeued text %s", os.Args[1])
}
