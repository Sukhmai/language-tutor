package api

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"connectrpc.com/connect"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sukhmai/language-tutor/internal/analytics"
	"github.com/sukhmai/language-tutor/internal/auth"
	"github.com/sukhmai/language-tutor/internal/db"
	askv1connect "github.com/sukhmai/language-tutor/internal/gen/ask/v1/askv1connect"
	coursev1connect "github.com/sukhmai/language-tutor/internal/gen/course/v1/coursev1connect"
	feedbackv1connect "github.com/sukhmai/language-tutor/internal/gen/feedback/v1/feedbackv1connect"
	practicev1connect "github.com/sukhmai/language-tutor/internal/gen/practice/v1/practicev1connect"
	textv1connect "github.com/sukhmai/language-tutor/internal/gen/text/v1/textv1connect"
	threadv1connect "github.com/sukhmai/language-tutor/internal/gen/thread/v1/threadv1connect"
	userv1connect "github.com/sukhmai/language-tutor/internal/gen/user/v1/userv1connect"
	vocabv1connect "github.com/sukhmai/language-tutor/internal/gen/vocab/v1/vocabv1connect"
	"github.com/sukhmai/language-tutor/internal/media"
	"github.com/sukhmai/language-tutor/internal/omnara"
	"github.com/sukhmai/language-tutor/internal/text"
)

type Server struct {
	db      *db.Queries
	handler http.Handler
}

func NewServer(pool *pgxpool.Pool, jobsClient *asynq.Client, mediaStore media.Store, pronunciation text.PronunciationScorer, analyzer text.AnalyzerClient, analyticsClient *analytics.Client, jwtSecret []byte, omnaraClient *omnara.Client, askTokenSecret []byte, release string) *Server {
	queries := db.New(pool)

	loggingInterceptor := newLoggingInterceptor()
	authRequiredInterceptor := auth.NewRequiredInterceptor(jwtSecret)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", newHealthHandler(pool, release))
	mux.Handle(feedbackv1connect.NewFeedbackServiceHandler(&FeedbackHandler{
		db:        queries,
		analytics: analyticsClient,
	}, connect.WithInterceptors(loggingInterceptor, authRequiredInterceptor)))
	mux.Handle(practicev1connect.NewPracticeServiceHandler(&VideoPracticeHandler{pool: pool, jobs: jobsClient, analytics: analyticsClient}, connect.WithInterceptors(loggingInterceptor, authRequiredInterceptor)))
	mux.Handle(textv1connect.NewTextServiceHandler(&TextHandler{
		db:            queries,
		jobsClient:    jobsClient,
		media:         mediaStore,
		pronunciation: pronunciation,
		analytics:     analyticsClient,
	}, connect.WithInterceptors(loggingInterceptor, authRequiredInterceptor)))
	mux.Handle(vocabv1connect.NewVocabServiceHandler(&VocabHandler{
		db:         queries,
		pool:       pool,
		jobsClient: jobsClient,
		analyzer:   analyzer,
		analytics:  analyticsClient,
	}, connect.WithInterceptors(loggingInterceptor, authRequiredInterceptor), connect.WithReadMaxBytes(26<<20), connect.WithSendMaxBytes(26<<20)))
	mux.Handle(threadv1connect.NewThreadServiceHandler(&ThreadHandler{
		db: queries,
	}, connect.WithInterceptors(loggingInterceptor, authRequiredInterceptor)))
	// UserService has no auth interceptor: UpsertOAuthUser must be reachable
	// before a session/JWT exists.
	mux.Handle(userv1connect.NewUserServiceHandler(&UserHandler{
		pool:      pool,
		db:        queries,
		analytics: analyticsClient,
	}, connect.WithInterceptors(loggingInterceptor)))
	mux.Handle(coursev1connect.NewCourseServiceHandler(&CourseHandler{
		pool:      pool,
		db:        queries,
		analytics: analyticsClient,
	}, connect.WithInterceptors(loggingInterceptor, authRequiredInterceptor)))

	// "Ask a tutor" is optional: without OMNARA_* the AskService RPCs and the
	// SSE stream are simply not mounted, and the RPC client the BFF calls
	// returns Unimplemented (surfaced to the UI as "tutor unavailable").
	if omnaraClient != nil {
		mux.Handle(askv1connect.NewAskServiceHandler(&AskHandler{
			db:          queries,
			omnara:      omnaraClient,
			tokenSecret: askTokenSecret,
			analytics:   analyticsClient,
		}, connect.WithInterceptors(loggingInterceptor, authRequiredInterceptor)))
		mux.HandleFunc("GET /ask/v1/stream", newAskStreamHandler(omnaraClient, jwtSecret, askTokenSecret))
	}

	handler := middleware.Logger(middleware.Recoverer(mux))

	return &Server{db: queries, handler: handler}
}

type databasePinger interface {
	Ping(context.Context) error
}

func newHealthHandler(pool databasePinger, release string) http.HandlerFunc {
	type response struct {
		Status  string `json:"status"`
		Release string `json:"release"`
	}

	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		status := http.StatusOK
		body := response{Status: "ok", Release: release}
		if err := pool.Ping(ctx); err != nil {
			status = http.StatusServiceUnavailable
			body.Status = "unavailable"
		}

		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(body)
	}
}

func (s *Server) Start(addr string) error {
	return http.ListenAndServe(addr, s.handler)
}
