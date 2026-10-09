package passkey

import (
	"context"
	"os"
	"testing"

	"github.com/redis/go-redis/v9"
)

func TestChallengeIsSingleUseAndKindBound(t *testing.T) {
	url := os.Getenv("PASSKEY_TEST_REDIS_URL")
	if url == "" {
		t.Skip("set PASSKEY_TEST_REDIS_URL for Redis integration test")
	}
	opts, err := redis.ParseURL(url)
	if err != nil {
		t.Fatal(err)
	}
	client := redis.NewClient(opts)
	defer client.Close()
	ctx := context.Background()
	store := NewChallenges(client)
	token, err := store.Save(ctx, "register", []byte("challenge"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Take(ctx, "login", token); err != redis.Nil {
		t.Fatalf("wrong challenge kind: %v", err)
	}
	value, err := store.Take(ctx, "register", token)
	if err != nil || string(value) != "challenge" {
		t.Fatalf("first use: %q, %v", value, err)
	}
	if _, err := store.Take(ctx, "register", token); err != redis.Nil {
		t.Fatalf("replay: %v", err)
	}
}
