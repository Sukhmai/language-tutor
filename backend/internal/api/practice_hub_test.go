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

func TestMondayOf(t *testing.T) {
	loc := time.UTC
	cases := []struct {
		date time.Time
		want string
	}{
		{time.Date(2026, 9, 23, 15, 30, 0, 0, loc), "2026-09-21"}, // Wednesday
		{time.Date(2026, 9, 21, 0, 0, 0, 0, loc), "2026-09-21"},   // Monday itself
		{time.Date(2026, 9, 20, 23, 59, 0, 0, loc), "2026-09-14"}, // Sunday -> prior Monday
	}
	for _, c := range cases {
		if got := mondayOf(c.date).Format("2006-01-02"); got != c.want {
			t.Errorf("mondayOf(%v) = %q, want %q", c.date, got, c.want)
		}
	}
}

func TestUsualSetsPerDay(t *testing.T) {
	today := time.Date(2026, 9, 23, 12, 0, 0, 0, time.UTC)
	dateStr := func(t time.Time) string { return t.Format("2006-01-02") }

	if got := usualSetsPerDay(map[string]int32{}, today, dateStr); got != practiceUsualDefault {
		t.Errorf("no history: got %d, want default %d", got, practiceUsualDefault)
	}

	counts := map[string]int32{
		dateStr(today):                   6,
		dateStr(today.AddDate(0, 0, -1)): 4,
		dateStr(today.AddDate(0, 0, -2)): 8, // clamps to max
		dateStr(today.AddDate(0, 0, -3)): 1, // clamps to min
	}
	got := usualSetsPerDay(counts, today, dateStr)
	// Active days: 6,4,8,1 -> median (4+6)/2 = 5, within [3,7] already.
	if got != 5 {
		t.Errorf("usualSetsPerDay = %d, want 5", got)
	}
}

func TestUsualSetsPerDayClamps(t *testing.T) {
	today := time.Date(2026, 9, 23, 12, 0, 0, 0, time.UTC)
	dateStr := func(t time.Time) string { return t.Format("2006-01-02") }
	counts := map[string]int32{dateStr(today): 9}
	if got := usualSetsPerDay(counts, today, dateStr); got != practiceUsualMax {
		t.Errorf("usualSetsPerDay = %d, want clamped max %d", got, practiceUsualMax)
	}
	counts = map[string]int32{dateStr(today): 1}
	if got := usualSetsPerDay(counts, today, dateStr); got != practiceUsualMin {
		t.Errorf("usualSetsPerDay = %d, want clamped min %d", got, practiceUsualMin)
	}
}

func TestBuildWeekRun(t *testing.T) {
	today := time.Date(2026, 9, 23, 12, 0, 0, 0, time.UTC) // Wednesday
	weekStart := mondayOf(today)
	dateStr := func(t time.Time) string { return t.Format("2006-01-02") }

	counts := map[string]int32{}
	// Keep the 3 weeks immediately before the current one (4 practiced days
	// each), leave the rest empty, and give the current week only 2 days so
	// far (not kept yet).
	for w := 1; w <= 3; w++ {
		start := weekStart.AddDate(0, 0, -7*w)
		for d := 0; d < 4; d++ {
			counts[dateStr(start.AddDate(0, 0, d))] = 1
		}
	}
	counts[dateStr(weekStart)] = 2
	counts[dateStr(weekStart.AddDate(0, 0, 1))] = 1

	run := buildWeekRun(counts, today, weekStart, dateStr)
	if run.WeekTarget != practiceWeekTarget {
		t.Errorf("WeekTarget = %d, want %d", run.WeekTarget, practiceWeekTarget)
	}
	if run.WeeksKept != 3 {
		t.Errorf("WeeksKept = %d, want 3 (streak breaks at the 4th week back, which is empty)", run.WeeksKept)
	}
	if len(run.RecentWeeks) != practiceWeekRunWeeks {
		t.Fatalf("RecentWeeks length = %d, want %d", len(run.RecentWeeks), practiceWeekRunWeeks)
	}
	if run.RecentWeeks[practiceWeekRunWeeks-1] {
		t.Errorf("current week should not be kept yet (only 2 of 4 target days practiced)")
	}
	if !run.RecentWeeks[practiceWeekRunWeeks-2] || !run.RecentWeeks[practiceWeekRunWeeks-4] {
		t.Errorf("the 3 weeks before current should all be kept: %v", run.RecentWeeks)
	}
	if run.CurrentWeek.DaysPracticed != 2 {
		t.Errorf("CurrentWeek.DaysPracticed = %d, want 2", run.CurrentWeek.DaysPracticed)
	}
	if len(run.CurrentWeek.Days) != 3 {
		t.Errorf("CurrentWeek.Days length = %d, want 3 (Mon..Wed)", len(run.CurrentWeek.Days))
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
