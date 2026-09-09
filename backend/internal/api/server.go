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
	textv1connect "github.com/sukhmai/language-tutor/internal/gen/text/v1/textv1connect"
	threadv1connect "github.com/sukhmai/language-tutor/internal/gen/thread/v1/threadv1connect"
	userv1connect "github.com/sukhmai/language-tutor/internal/gen/user/v1/userv1connect"
	vocabv1connect "github.com/sukhmai/language-tutor/internal/gen/vocab/v1/vocabv1connect"
	"github.com/sukhmai/language-tutor/internal/media"
	"github.com/sukhmai/language-tutor/internal/text"
)

type Server struct {
	db      *db.Queries
	handler http.Handler
}

func NewServer(pool *pgxpool.Pool, jobsClient *asynq.Client, mediaStore media.Store, pronunciation text.PronunciationScorer, analyticsClient *analytics.Client, jwtSecret []byte) *Server {
	queries := db.New(pool)

	loggingInterceptor := newLoggingInterceptor()
	authRequiredInterceptor := auth.NewRequiredInterceptor(jwtSecret)

	mux := http.NewServeMux()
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
		analytics:  analyticsClient,
	}, connect.WithInterceptors(loggingInterceptor, authRequiredInterceptor)))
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

	handler := middleware.Logger(middleware.Recoverer(mux))

	return &Server{db: queries, handler: handler}
}

func (s *Server) Start(addr string) error {
	return http.ListenAndServe(addr, s.handler)
}
