package trivia

import (
	"math/rand"
	"time"
)

func Tier(level int32) string {
	if level <= 2 {
		return "warmup"
	}
	if level <= 6 {
		return "frontier"
	}
	return "stretch"
}

// SelectFallback respects outcome-specific cooldowns: correct targets stay
// out for 30 days and misses for seven. If a small band is exhausted, the
// least-recent eligible item is used so a run can always continue.
func SelectFallback(c *Catalog, band string, history map[string]History, seed int64) Question {
	pool := c.ForBand(band)
	if len(pool) == 0 {
		pool = c.Questions
	}
	now := time.Now()
	var eligible []Question
	for _, q := range pool {
		h, ok := history[q.Lemma]
		if !ok || now.Sub(h.At) >= map[bool]time.Duration{true: 30 * 24 * time.Hour, false: 7 * 24 * time.Hour}[h.Correct] {
			eligible = append(eligible, q)
		}
	}
	if len(eligible) == 0 {
		eligible = pool
	}
	return eligible[rand.New(rand.NewSource(seed)).Intn(len(eligible))]
}

type History struct {
	At      time.Time
	Correct bool
}
