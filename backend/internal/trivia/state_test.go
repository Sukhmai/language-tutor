package trivia

import "testing"

func TestSurvivalTransitions(t *testing.T) {
	s := RunState{}
	s = ApplyOutcome(s, true, 1)
	if s.Solved != 1 || s.CurrentStreak != 1 || s.LongestStreak != 1 || s.DifficultyLevel != 2 {
		t.Fatalf("early solve: %+v", s)
	}
	s = ApplyOutcome(s, true, 4)
	if s.DifficultyLevel != 3 || s.CurrentStreak != 2 || s.LongestStreak != 2 {
		t.Fatalf("late solve: %+v", s)
	}
	s = ApplyOutcome(s, false, 4)
	if s.Strikes != 1 || s.CurrentStreak != 0 || s.DifficultyLevel != 2 {
		t.Fatalf("miss: %+v", s)
	}
	s = ApplyOutcome(ApplyOutcome(s, false, 4), false, 4)
	if !s.Completed || s.Strikes != 3 {
		t.Fatalf("third strike: %+v", s)
	}
	frozen := ApplyOutcome(s, true, 1)
	if frozen != s {
		t.Fatalf("completed state changed: %+v", frozen)
	}
}
func TestDifficultyFloorsAtZero(t *testing.T) {
	s := ApplyOutcome(RunState{}, false, 1)
	if s.DifficultyLevel != 0 {
		t.Fatalf("level=%d", s.DifficultyLevel)
	}
}
