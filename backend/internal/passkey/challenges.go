package passkey

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

const challengeTTL = 5 * time.Minute

type Challenges struct{ redis *redis.Client }

func NewChallenges(client *redis.Client) *Challenges { return &Challenges{redis: client} }

func (s *Challenges) Save(ctx context.Context, kind string, data []byte) (string, error) {
	token := uuid.NewString()
	err := s.redis.Set(ctx, "passkey:"+kind+":"+token, data, challengeTTL).Err()
	return token, err
}

func (s *Challenges) Take(ctx context.Context, kind, token string) ([]byte, error) {
	return s.redis.GetDel(ctx, "passkey:"+kind+":"+token).Bytes()
}
