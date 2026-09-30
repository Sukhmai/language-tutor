package auth

import (
	"context"
	"errors"
	"strings"

	"connectrpc.com/connect"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

type contextKey struct{}

// UserIDFromContext returns the authenticated user ID, or an empty string
// if the request is unauthenticated.
func UserIDFromContext(ctx context.Context) string {
	id, _ := ctx.Value(contextKey{}).(string)
	return id
}

// WithUserID returns ctx carrying userID as the authenticated user, as the
// interceptor stores it. For tests that call handlers directly.
func WithUserID(ctx context.Context, userID string) context.Context {
	return context.WithValue(ctx, contextKey{}, userID)
}

// Interceptor verifies JWT bearer tokens on every request and stores the
// user ID in context. When required is true, requests without a valid token
// are rejected immediately. When required is false, missing tokens are allowed
// through — handlers may call UserIDFromContext to personalise responses.
// Present but invalid tokens are always rejected.
type Interceptor struct {
	secret   []byte
	required bool
}

func NewOptionalInterceptor(secret []byte) *Interceptor {
	return &Interceptor{secret: secret, required: false}
}

func NewRequiredInterceptor(secret []byte) *Interceptor {
	return &Interceptor{secret: secret, required: true}
}

func (i *Interceptor) WrapUnary(next connect.UnaryFunc) connect.UnaryFunc {
	return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
		ctx, err := i.authenticate(ctx, req.Header().Get("Authorization"))
		if err != nil {
			return nil, err
		}
		return next(ctx, req)
	}
}

func (i *Interceptor) WrapStreamingClient(next connect.StreamingClientFunc) connect.StreamingClientFunc {
	return func(ctx context.Context, spec connect.Spec) connect.StreamingClientConn {
		return next(ctx, spec)
	}
}

func (i *Interceptor) WrapStreamingHandler(next connect.StreamingHandlerFunc) connect.StreamingHandlerFunc {
	return func(ctx context.Context, conn connect.StreamingHandlerConn) error {
		ctx, err := i.authenticate(ctx, conn.RequestHeader().Get("Authorization"))
		if err != nil {
			return err
		}
		return next(ctx, conn)
	}
}

func (i *Interceptor) authenticate(ctx context.Context, header string) (context.Context, error) {
	if header == "" {
		if i.required {
			return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("authentication required"))
		}
		return ctx, nil
	}

	userID, err := BearerUserID(header, i.secret)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, err)
	}

	return context.WithValue(ctx, contextKey{}, userID), nil
}

// BearerUserID verifies an "Authorization: Bearer <jwt>" header the same way
// the Connect interceptor does — HMAC signing method, expiration required,
// non-empty subject — and returns the subject claim (the user UUID string).
//
// It exists for plain http.Handler routes that sit outside the Connect
// interceptor chain (e.g. the ask SSE stream endpoint), which still receive a
// BFF-minted JWT and need the same verification.
func BearerUserID(authHeader string, secret []byte) (string, error) {
	tokenStr, ok := strings.CutPrefix(authHeader, "Bearer ")
	if !ok {
		return "", errors.New("malformed Authorization header")
	}

	token, err := jwt.Parse(tokenStr, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errors.New("unexpected signing method")
		}
		return secret, nil
	}, jwt.WithExpirationRequired())
	if err != nil {
		return "", err
	}

	userID, err := token.Claims.GetSubject()
	if err != nil || userID == "" {
		return "", errors.New("missing subject claim")
	}
	return userID, nil
}

// RequiredUserID extracts the authenticated user's UUID from context as a pgtype.UUID.
// Returns CodeUnauthenticated if no user is present, CodeInternal if the stored
// ID is somehow malformed. Use this in any handler behind NewRequiredInterceptor.
func RequiredUserID(ctx context.Context) (pgtype.UUID, error) {
	raw := UserIDFromContext(ctx)
	if raw == "" {
		return pgtype.UUID{}, connect.NewError(connect.CodeUnauthenticated, errors.New("authentication required"))
	}
	uid, err := uuid.Parse(raw)
	if err != nil {
		return pgtype.UUID{}, connect.NewError(connect.CodeInternal, errors.New("malformed user ID in token"))
	}
	return pgtype.UUID{Bytes: uid, Valid: true}, nil
}
