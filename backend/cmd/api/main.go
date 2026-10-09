package main

import (
	"context"
	"log"
	"os"

	"github.com/hibiken/asynq"
	"github.com/joho/godotenv"
	"github.com/redis/go-redis/v9"
	"github.com/sukhmai/language-tutor/internal/analytics"
	"github.com/sukhmai/language-tutor/internal/api"
	"github.com/sukhmai/language-tutor/internal/jobs"
	"github.com/sukhmai/language-tutor/internal/media"
	"github.com/sukhmai/language-tutor/internal/omnara"
	"github.com/sukhmai/language-tutor/internal/postgres"
	"github.com/sukhmai/language-tutor/internal/text"
)

func main() {
	_ = godotenv.Load() // loads .env if present; no-op in production

	ctx := context.Background()
	analyticsClient := analytics.NewFromEnv(os.Getenv, "api")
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
	redisOptions, err := redis.ParseURL(redisURL)
	if err != nil {
		log.Fatalf("redis passkey client: %v", err)
	}
	redisClient := redis.NewClient(redisOptions)
	defer redisClient.Close()
	rpID, rpOrigin := os.Getenv("WEBAUTHN_RPID"), os.Getenv("WEBAUTHN_ORIGIN")
	if rpID == "" || rpOrigin == "" {
		if os.Getenv("APP_ENV") == "production" || os.Getenv("NODE_ENV") == "production" {
			log.Fatal("WEBAUTHN_RPID and WEBAUTHN_ORIGIN are required in production")
		}
		if rpID == "" {
			rpID = "localhost"
		}
		if rpOrigin == "" {
			rpOrigin = "http://localhost:5173"
		}
	}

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

	// Pronunciation scoring is optional: without an Azure Speech key the
	// shadowing RPC returns FailedPrecondition and the rest of the API is
	// unaffected (mirrors the R2 media store above).
	var pronunciation text.PronunciationScorer
	if azureKey, azureRegion := os.Getenv("AZURE_SPEECH_KEY"), os.Getenv("AZURE_SPEECH_REGION"); azureKey != "" && azureRegion != "" {
		pronunciation = text.NewAzurePronunciationScorer(azureKey, azureRegion)
	} else {
		log.Println("AZURE_SPEECH_KEY / AZURE_SPEECH_REGION not set; shadowing pronunciation scoring is disabled")
	}
	analyzerURL := os.Getenv("ANALYZER_URL")
	if analyzerURL == "" {
		analyzerURL = "http://localhost:50051"
	}
	analyzerClient := text.NewAnalyzerClient(analyzerURL)

	// "Ask a tutor" is optional: without OMNARA_TOKEN the feature is disabled
	// and the rest of the API is unaffected (mirrors the pronunciation scorer
	// and R2 media store above). When the token is set, the org/project/config
	// ids are mandatory — a half-configured client would fail every call.
	var omnaraClient *omnara.Client
	if omnaraToken := os.Getenv("OMNARA_TOKEN"); omnaraToken != "" {
		orgID, projectID, agentConfig := os.Getenv("OMNARA_ORG_ID"), os.Getenv("OMNARA_PROJECT_ID"), os.Getenv("OMNARA_AGENT_CONFIG")
		if orgID == "" || projectID == "" || agentConfig == "" {
			log.Fatal("OMNARA_TOKEN is set but OMNARA_ORG_ID / OMNARA_PROJECT_ID / OMNARA_AGENT_CONFIG are missing")
		}
		omnaraClient = omnara.New(omnara.Config{
			BaseURL:     os.Getenv("OMNARA_API"), // empty -> omnara.DefaultBaseURL
			Token:       omnaraToken,
			OrgID:       orgID,
			ProjectID:   projectID,
			AgentConfig: agentConfig,
		})
	} else {
		log.Println("OMNARA_TOKEN not set; the ask-a-tutor feature is disabled")
	}

	// Conversation tokens get their own secret when provided, else they ride
	// the shared JWT secret. Either way they are opaque to the browser.
	askTokenSecret := []byte(jwtSecret)
	if s := os.Getenv("ASK_TOKEN_SECRET"); s != "" {
		askTokenSecret = []byte(s)
	}

	srv, err := api.NewServer(pool, jobsClient, redisClient, rpID, rpOrigin, mediaStore, pronunciation, analyzerClient, analyticsClient, []byte(jwtSecret), omnaraClient, askTokenSecret, os.Getenv("RELEASE_SHA"))
	if err != nil {
		log.Fatalf("webauthn: %v", err)
	}
	log.Fatal(srv.Start(":8080"))
}
