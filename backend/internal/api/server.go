package api

import (
	"net/http"

	"connectrpc.com/connect"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/sukhmai/language-tutor/internal/db"
	textv1connect "github.com/sukhmai/language-tutor/internal/gen/text/v1/textv1connect"
)

type Server struct {
	db      *db.Queries
	handler http.Handler
}

func NewServer(pool *pgxpool.Pool, rdb *redis.Client) *Server {
	queries := db.New(pool)

	loggingInterceptor := newLoggingInterceptor()

	mux := http.NewServeMux()
	mux.Handle(textv1connect.NewTextServiceHandler(&TextHandler{
		db:  queries,
		rdb: rdb,
	}, connect.WithInterceptors(loggingInterceptor)))

	handler := middleware.Logger(middleware.Recoverer(mux))

	return &Server{db: queries, handler: handler}
}

func (s *Server) Start(addr string) error {
	return http.ListenAndServe(addr, s.handler)
}
