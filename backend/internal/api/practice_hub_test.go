package api

import (
	"testing"
	"time"
)

func TestMasteryBucketMatchesTierName(t *testing.T) {
	cases := []struct {
		score float64
		want  string
	}{
		{0.0, "learning"},
		{0.59, "learning"},
		{0.6, "familiar"},
		{0.74, "familiar"},
		{0.75, "strong"},
		{0.89, "strong"},
		{0.9, "known"},
		{1.0, "known"},
	}
	for _, c := range cases {
		if got := tierName(masteryBucket(c.score)); got != c.want {
			t.Errorf("tierName(masteryBucket(%v)) = %q, want %q", c.score, got, c.want)
		}
	}
	if tierName(-1) != "new" {
		t.Errorf("tierName(-1) = %q, want %q", tierName(-1), "new")
	}
}

func TestHumanizeSince(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{30 * time.Second, "just now"},
		{1 * time.Minute, "1 minute ago"},
		{12 * time.Minute, "12 minutes ago"},
		{1 * time.Hour, "1 hour ago"},
		{5 * time.Hour, "5 hours ago"},
		{50 * time.Hour, "2 days ago"},
	}
	for _, c := range cases {
		if got := humanizeSince(c.d); got != c.want {
			t.Errorf("humanizeSince(%v) = %q, want %q", c.d, got, c.want)
		}
	}
}
