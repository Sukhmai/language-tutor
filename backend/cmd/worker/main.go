package main

import (
	"context"
	"log"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/hibiken/asynq"
	"github.com/joho/godotenv"
	"github.com/sukhmai/language-tutor/internal/jobs"
	"github.com/sukhmai/language-tutor/internal/postgres"
	"github.com/sukhmai/language-tutor/internal/text"
	"github.com/sukhmai/language-tutor/internal/youtube"
)

func main() {
	_ = godotenv.Load()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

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

	analyzerURL := os.Getenv("ANALYZER_URL")
	if analyzerURL == "" {
		log.Fatal("ANALYZER_URL is not set")
	}
	analyzer := text.NewAnalyzerClient(analyzerURL)

	geminiAPIKey := os.Getenv("GEMINI_API_KEY")
	if geminiAPIKey == "" {
		log.Fatal("GEMINI_API_KEY is not set")
	}
	geminiModel := os.Getenv("GEMINI_MODEL")
	if geminiModel == "" {
		geminiModel = "gemini-flash-latest"
	}
	translator, err := text.NewGeminiTranslatorClient(ctx, geminiAPIKey, geminiModel)
	if err != nil {
		log.Fatalf("translator: %v", err)
	}

	anthropicAPIKey := os.Getenv("ANTHROPIC_API_KEY")
	if anthropicAPIKey == "" {
		log.Fatal("ANTHROPIC_API_KEY is not set")
	}
	anthropicModel := os.Getenv("ANTHROPIC_MODEL")
	if anthropicModel == "" {
		anthropicModel = "claude-haiku-4-5"
	}
	segmenter := text.NewAnthropicSegmenterClient(anthropicAPIKey, anthropicModel)

	youtubeClient := youtube.NewClient()

	handlers := text.NewHandlers(pool, analyzer, translator, segmenter, youtubeClient, jobsClient)

	mux := asynq.NewServeMux()
	mux.HandleFunc(jobs.TypeAnalyzeText, handlers.HandleAnalyze)
	mux.HandleFunc(jobs.TypeTranslateText, handlers.HandleTranslate)
	mux.HandleFunc(jobs.TypeFetchTranscript, handlers.HandleFetchTranscript)

	srv := asynq.NewServer(redisConnOpt, jobs.NewServerConfig())

	slog.Info("text worker starting")
	if err := srv.Run(mux); err != nil {
		log.Fatalf("text worker: %v", err)
	}
}
