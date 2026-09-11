package api

import (
	"net/http"

	"connectrpc.com/connect"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sukhmai/language-tutor/internal/analytics"
	"github.com/sukhmai/language-tutor/internal/auth"
	"github.com/sukhmai/language-tutor/internal/db"
	askv1connect "github.com/sukhmai/language-tutor/internal/gen/ask/v1/askv1connect"
	feedbackv1connect "github.com/sukhmai/language-tutor/internal/gen/feedback/v1/feedbackv1connect"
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

func NewServer(pool *pgxpool.Pool, jobsClient *asynq.Client, mediaStore media.Store, pronunciation text.PronunciationScorer, analyzer text.AnalyzerClient, analyticsClient *analytics.Client, jwtSecret []byte, omnaraClient *omnara.Client, askTokenSecret []byte) *Server {
	queries := db.New(pool)

	loggingInterceptor := newLoggingInterceptor()
	authRequiredInterceptor := auth.NewRequiredInterceptor(jwtSecret)

	mux := http.NewServeMux()
	mux.Handle(feedbackv1connect.NewFeedbackServiceHandler(&FeedbackHandler{
		db:        queries,
		analytics: analyticsClient,
	}, connect.WithInterceptors(loggingInterceptor, authRequiredInterceptor)))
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

func (s *Server) Start(addr string) error {
	return http.ListenAndServe(addr, s.handler)
}
