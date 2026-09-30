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
	"github.com/sukhmai/language-tutor/internal/analytics"
	"github.com/sukhmai/language-tutor/internal/jobs"
	"github.com/sukhmai/language-tutor/internal/media"
	"github.com/sukhmai/language-tutor/internal/postgres"
	"github.com/sukhmai/language-tutor/internal/practice"
	"github.com/sukhmai/language-tutor/internal/text"
	"github.com/sukhmai/language-tutor/internal/youtube"
)

func main() {
	_ = godotenv.Load()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	analyticsClient := analytics.NewFromEnv(os.Getenv, "worker")
	defer analyticsClient.Close()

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

	anthropicAPIKey := os.Getenv("ANTHROPIC_API_KEY")
	if anthropicAPIKey == "" {
		log.Fatal("ANTHROPIC_API_KEY is not set")
	}
	anthropicModel := os.Getenv("ANTHROPIC_MODEL")
	if anthropicModel == "" {
		anthropicModel = "claude-haiku-4-5"
	}
	translator := text.NewAnthropicTranslatorClient(anthropicAPIKey, anthropicModel)
	segmenter := text.NewAnthropicSegmenterClient(anthropicAPIKey, anthropicModel)
	productionGrader := practice.NewAnthropicProductionGrader(anthropicAPIKey, anthropicModel)
	var transcriber text.AudioTranscriber
	if assemblyAIAPIKey := os.Getenv("ASSEMBLYAI_API_KEY"); assemblyAIAPIKey != "" {
		transcriber = text.NewAssemblyAITranscriber(assemblyAIAPIKey)
	} else {
		slog.Warn("ASSEMBLYAI_API_KEY is not set; YouTube submissions will use caption fallback")
	}

	youtubeClient := youtube.NewClient()
	var mediaStore media.Store
	r2Config := media.ConfigFromEnv(os.Getenv)
	if r2Config.Enabled() {
		mediaStore, err = media.NewR2Store(ctx, r2Config)
		if err != nil {
			log.Fatalf("R2: %v", err)
		}
	} else {
		slog.Warn("R2 is not configured; YouTube submissions will use caption fallback")
	}

	handlers := text.NewHandlers(pool, analyzer, translator, segmenter, transcriber, youtubeClient, mediaStore, jobsClient, analyticsClient)
	practiceHandlers := practice.NewHandlers(pool, analyzer, productionGrader, analyticsClient, anthropicAPIKey, anthropicModel)

	mux := asynq.NewServeMux()
	mux.HandleFunc(jobs.TypeAnalyzeText, handlers.InstrumentJob(jobs.TypeAnalyzeText, handlers.HandleAnalyze))
	mux.HandleFunc(jobs.TypeTranslateText, handlers.InstrumentJob(jobs.TypeTranslateText, handlers.HandleTranslate))
	mux.HandleFunc(jobs.TypeFetchTranscript, handlers.InstrumentJob(jobs.TypeFetchTranscript, handlers.HandleFetchTranscript))
	mux.HandleFunc(jobs.TypeFormatTranscript, handlers.InstrumentJob(jobs.TypeFormatTranscript, handlers.HandleFormatTranscript))
	mux.HandleFunc(jobs.TypeAlignTextAudio, handlers.InstrumentJob(jobs.TypeAlignTextAudio, handlers.HandleAlignTextAudio))
	mux.HandleFunc(jobs.TypePlanExcerpts, handlers.InstrumentJob(jobs.TypePlanExcerpts, handlers.HandlePlanExcerpts))
	mux.HandleFunc(jobs.TypeScoreShadowProsody, handlers.InstrumentJob(jobs.TypeScoreShadowProsody, handlers.HandleScoreShadowProsody))
	mux.HandleFunc(jobs.TypeGenerateLemmaSenses, handlers.InstrumentJob(jobs.TypeGenerateLemmaSenses, handlers.HandleGenerateLemmaSenses))
	mux.HandleFunc(jobs.TypeBackfillProbeWordContexts, handlers.InstrumentJob(jobs.TypeBackfillProbeWordContexts, handlers.HandleBackfillProbeWordContexts))
	mux.HandleFunc(jobs.TypeGradeProduction, practiceHandlers.HandleGradeProduction)
	mux.HandleFunc(jobs.TypeGeneratePracticeQuestion, practiceHandlers.HandleGeneratePracticeQuestion)
	mux.HandleFunc(jobs.TypeGradeVideoUse, practiceHandlers.HandleGradeVideoUse)

	srv := asynq.NewServer(redisConnOpt, jobs.NewServerConfig())

	slog.Info("text worker starting")
	if err := srv.Run(mux); err != nil {
		log.Fatalf("text worker: %v", err)
	}
}
