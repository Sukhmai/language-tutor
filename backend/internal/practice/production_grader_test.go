package practice

import "testing"

func TestProductionScoresSeparatesMasteryFromAmbition(t *testing.T) {
	tests := []struct {
		name    string
		grade   ProductionGrade
		outcome float64
		points  int
	}{
		{"correct simple", ProductionGrade{TargetUse: "correct", TaskFulfilled: true}, 1, 3},
		{"correct ambitious", ProductionGrade{TargetUse: "correct", TaskFulfilled: true, DetailSuccess: true, AmbitionSuccess: true}, 1, 5},
		{"partial detailed", ProductionGrade{TargetUse: "partial", TaskFulfilled: true, DetailSuccess: true}, .5, 3},
		{"fragment", ProductionGrade{TargetUse: "correct"}, 0, 0},
		{"incorrect verbose", ProductionGrade{TargetUse: "incorrect", DetailSuccess: true, AmbitionSuccess: true}, 0, 0},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			outcome, points := productionScores(test.grade)
			if outcome != test.outcome || points != test.points {
				t.Fatalf("got outcome=%v points=%d, want outcome=%v points=%d", outcome, points, test.outcome, test.points)
			}
		})
	}
}
