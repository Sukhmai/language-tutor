// Package ask holds the server-side pieces of the "Ask a tutor" feature that
// are independent of the Connect handler: the opaque conversation token and
// the linguistic context block sent to the tutor agent.
package ask

import (
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// ErrInvalidToken is returned for any conversation token that fails signature,
// expiry, or shape validation.
var ErrInvalidToken = errors.New("ask: invalid conversation token")

// ConversationClaims is the payload of a conversation token. It binds a browser
// session to one Omnara agent without ever exposing the agent id: the token is
// signed by the API and only the API reads it back.
type ConversationClaims struct {
	OmnaraAgentID string // the Omnara agent instance this conversation drives
	Sub           string // users.id UUID string — must match the caller's auth subject
	TextID        string // texts.id the selection came from (informational)
	TokenStart    int32  // selected token range, inclusive (informational)
	TokenEnd      int32
}

type jwtClaims struct {
	jwt.RegisteredClaims
	OmnaraAgentID string `json:"agt"`
	TextID        string `json:"txt"`
	TokenStart    int32  `json:"ts"`
	TokenEnd      int32  `json:"te"`
}

// MintConversationToken signs a short-lived HS256 token for c.
func MintConversationToken(secret []byte, c ConversationClaims, ttl time.Duration) (string, error) {
	now := time.Now()
	claims := jwtClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   c.Sub,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
		},
		OmnaraAgentID: c.OmnaraAgentID,
		TextID:        c.TextID,
		TokenStart:    c.TokenStart,
		TokenEnd:      c.TokenEnd,
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(secret)
}

// ParseConversationToken verifies a token and returns its claims. It applies
// the same rules as the auth interceptor: HMAC signing method only, expiration
// required.
func ParseConversationToken(secret []byte, raw string) (ConversationClaims, error) {
	if raw == "" {
		return ConversationClaims{}, ErrInvalidToken
	}
	var claims jwtClaims
	_, err := jwt.ParseWithClaims(raw, &claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errors.New("unexpected signing method")
		}
		return secret, nil
	}, jwt.WithExpirationRequired())
	if err != nil {
		return ConversationClaims{}, errors.Join(ErrInvalidToken, err)
	}
	if claims.OmnaraAgentID == "" || claims.Subject == "" {
		return ConversationClaims{}, ErrInvalidToken
	}
	return ConversationClaims{
		OmnaraAgentID: claims.OmnaraAgentID,
		Sub:           claims.Subject,
		TextID:        claims.TextID,
		TokenStart:    claims.TokenStart,
		TokenEnd:      claims.TokenEnd,
	}, nil
}
