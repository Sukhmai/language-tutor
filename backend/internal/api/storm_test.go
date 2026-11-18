package api

import (
	"math"
	"testing"
	"time"

	practicev1 "github.com/sukhmai/language-tutor/internal/gen/practice/v1"
	"github.com/sukhmai/language-tutor/internal/storm"
)

func TestStormParams(t *testing.T) {
	// No tuning: server defaults, with the client's level passed through.
	got := stormParams(&practicev1.StartStormRequest{LevelRank: 1700})
	want := storm.DefaultParams()
	want.LevelRank = 1700
	if got != want {
		t.Errorf("defaults = %+v, want %+v", got, want)
	}
	// Tuning overrides the defaults, a negative offset included.
	got = stormParams(&practicev1.StartStormRequest{
		LevelRank: 900,
		Tuning:    &practicev1.StormTuning{PlateauOffset: -0.8, WarmupWords: 30, StartRank: 40, Jitter: 0.5},
	})
	if got.PlateauOffset != -0.8 || got.WarmupWords != 30 || got.StartRank != 40 || got.Jitter != 0.5 || got.LevelRank != 900 {
		t.Errorf("tuning not applied: %+v", got)
	}
	// Hostile values are clamped, not trusted.
	got = stormParams(&practicev1.StartStormRequest{
		LevelRank: math.NaN(),
		Tuning:    &practicev1.StormTuning{PlateauOffset: math.Inf(1), WarmupWords: 1 << 30, Jitter: -1},
	})
	if got.LevelRank != 0 || got.WarmupWords != 80 || got.Jitter != 0 || got.PlateauOffset != storm.DefaultParams().PlateauOffset {
		t.Errorf("hostile input not clamped: %+v", got)
	}
}

func TestStormBounds(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip("tzdata unavailable")
	}
	// Sunday 1 Nov 2026, 23:30 in New York (already Monday in UTC).
	now := time.Date(2026, time.November, 1, 23, 30, 0, 0, ny)
	day, week, month := stormBounds(now)
	if want := time.Date(2026, time.November, 1, 0, 0, 0, 0, ny); !day.Equal(want) {
		t.Errorf("day = %v, want %v", day, want)
	}
	// Week starts Monday: the Sunday belongs to the week of Mon 26 Oct.
	if want := time.Date(2026, time.October, 26, 0, 0, 0, 0, ny); !week.Equal(want) {
		t.Errorf("week = %v, want %v", week, want)
	}
	if want := time.Date(2026, time.November, 1, 0, 0, 0, 0, ny); !month.Equal(want) {
		t.Errorf("month = %v, want %v", month, want)
	}
	// The week starts in October, before the month does.
	if !week.Before(month) {
		t.Errorf("week %v should precede month %v here", week, month)
	}
}
