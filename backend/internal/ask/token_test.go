package ask

import (
	"errors"
	"testing"
	"time"
)

func TestConversationTokenRoundTrip(t *testing.T) {
	secret := []byte("test-secret")
	want := ConversationClaims{
		OmnaraAgentID: "agt_123",
		Sub:           "user-uuid",
		TextID:        "text-uuid",
		TokenStart:    4,
		TokenEnd:      7,
	}
	tok, err := MintConversationToken(secret, want, 30*time.Minute)
	if err != nil {
		t.Fatalf("mint: %v", err)
	}
	got, err := ParseConversationToken(secret, tok)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if got != want {
		t.Fatalf("round trip mismatch\n got %+v\nwant %+v", got, want)
	}
}

func TestConversationTokenRejectsExpired(t *testing.T) {
	secret := []byte("test-secret")
	tok, err := MintConversationToken(secret, ConversationClaims{OmnaraAgentID: "agt_1", Sub: "u"}, -time.Minute)
	if err != nil {
		t.Fatalf("mint: %v", err)
	}
	if _, err := ParseConversationToken(secret, tok); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("want ErrInvalidToken for expired token, got %v", err)
	}
}

func TestConversationTokenRejectsWrongSecret(t *testing.T) {
	tok, err := MintConversationToken([]byte("secret-a"), ConversationClaims{OmnaraAgentID: "agt_1", Sub: "u"}, time.Hour)
	if err != nil {
		t.Fatalf("mint: %v", err)
	}
	if _, err := ParseConversationToken([]byte("secret-b"), tok); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("want ErrInvalidToken for wrong secret, got %v", err)
	}
}

func TestConversationTokenRejectsGarbage(t *testing.T) {
	if _, err := ParseConversationToken([]byte("s"), "not-a-jwt"); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("want ErrInvalidToken for garbage, got %v", err)
	}
	if _, err := ParseConversationToken([]byte("s"), ""); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("want ErrInvalidToken for empty, got %v", err)
	}
}
