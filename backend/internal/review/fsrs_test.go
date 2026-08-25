package review

import (
	"testing"
	"time"

	gofsrs "github.com/open-spaced-repetition/go-fsrs/v3"
)

func TestFuzzReviewInterval(t *testing.T) {
	now := time.Date(2026, time.January, 12, 9, 30, 0, 0, time.UTC)
	base := gofsrs.Card{
		State:         gofsrs.Review,
		ScheduledDays: 5,
		Due:           now.Add(5 * 24 * time.Hour),
	}
	current := Card{ScheduledDays: 5, FuzzSeed: "card-1"}

	first := fuzzReviewInterval(base, current, GradeGood, now)
	second := fuzzReviewInterval(base, current, GradeGood, now)
	if first.ScheduledDays != second.ScheduledDays || !first.Due.Equal(second.Due) {
		t.Fatalf("same scheduling event produced different fuzz: first=%+v second=%+v", first, second)
	}
	if !first.Due.Equal(now.Add(time.Duration(first.ScheduledDays) * 24 * time.Hour)) {
		t.Fatalf("due date does not match fuzzed interval: due=%v days=%d", first.Due, first.ScheduledDays)
	}
	if first.ScheduledDays < 4 || first.ScheduledDays > 6 {
		t.Fatalf("fuzzed 5-day interval = %d, want 4..6", first.ScheduledDays)
	}
}

func TestScheduleAppliesReviewFuzz(t *testing.T) {
	now := time.Date(2026, time.January, 12, 9, 30, 0, 0, time.UTC)
	card := Card{
		State:         int16(gofsrs.Review),
		Stability:     10,
		Difficulty:    5,
		Reps:          4,
		ScheduledDays: 5,
		Due:           now,
		LastReview:    now.Add(-5 * 24 * time.Hour),
		FuzzSeed:      "card-1",
	}

	got := Schedule(card, GradeGood, now)
	if got.FuzzSeed != card.FuzzSeed {
		t.Fatalf("Schedule dropped fuzz seed: got %q, want %q", got.FuzzSeed, card.FuzzSeed)
	}
	if got.State == int16(gofsrs.Review) && got.ScheduledDays >= 3 &&
		!got.Due.Equal(now.Add(time.Duration(got.ScheduledDays)*24*time.Hour)) {
		t.Fatalf("review due date does not match fuzzed interval: due=%v days=%d", got.Due, got.ScheduledDays)
	}
}

func TestFuzzReviewIntervalSkipsShortIntervals(t *testing.T) {
	now := time.Date(2026, time.January, 12, 9, 30, 0, 0, time.UTC)
	for _, days := range []uint64{0, 1, 2} {
		next := gofsrs.Card{
			State:         gofsrs.Review,
			ScheduledDays: days,
			Due:           now.Add(time.Duration(days) * 24 * time.Hour),
		}
		got := fuzzReviewInterval(next, Card{ScheduledDays: int32(days)}, GradeGood, now)
		if got.ScheduledDays != days || !got.Due.Equal(next.Due) {
			t.Fatalf("interval %d was fuzzed: got days=%d due=%v", days, got.ScheduledDays, got.Due)
		}
	}
}

func TestFuzzReviewIntervalDoesNotRegressPreviousInterval(t *testing.T) {
	now := time.Date(2026, time.January, 12, 9, 30, 0, 0, time.UTC)
	next := gofsrs.Card{
		State:         gofsrs.Review,
		ScheduledDays: 100,
		Due:           now.Add(100 * 24 * time.Hour),
	}
	got := fuzzReviewInterval(next, Card{ScheduledDays: 99}, GradeGood, now)
	if got.ScheduledDays < 100 {
		t.Fatalf("fuzz regressed from previous interval: got %d days", got.ScheduledDays)
	}
}
