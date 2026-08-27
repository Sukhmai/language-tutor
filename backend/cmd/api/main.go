package main

import (
	"context"
	"log"
	"os"

	"github.com/hibiken/asynq"
	"github.com/joho/godotenv"
	"github.com/sukhmai/language-tutor/internal/api"
	"github.com/sukhmai/language-tutor/internal/jobs"
	"github.com/sukhmai/language-tutor/internal/media"
	"github.com/sukhmai/language-tutor/internal/postgres"
)

func main() {
	_ = godotenv.Load() // loads .env if present; no-op in production

	ctx := context.Background()

	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("DATABASE_URL is not set")
	}

	pool, err := postgres.New(ctx, dsn)
	if err != nil {
		log.Fatalf("postgres: %v", err)
	}
	defer pool.Close()

	redisURL := os.Getenv("REDIS_URL")
	if redisURL == "" {
		redisURL = "redis://localhost:6379"
	}
	redisConnOpt, err := asynq.ParseRedisURI(redisURL)
	if err != nil {
		log.Fatalf("redis: %v", err)
	}
	jobsClient := jobs.NewClient(redisConnOpt)
	defer jobsClient.Close()

	jwtSecret := os.Getenv("JWT_SECRET")
	if jwtSecret == "" {
		log.Fatal("JWT_SECRET is not set")
	}

	var mediaStore media.Store
	r2Config := media.ConfigFromEnv(os.Getenv)
	if r2Config.Enabled() {
		mediaStore, err = media.NewR2Store(ctx, r2Config)
		if err != nil {
			log.Fatalf("R2: %v", err)
		}
	}

	srv := api.NewServer(pool, jobsClient, mediaStore, []byte(jwtSecret))
	log.Fatal(srv.Start(":8080"))
}
