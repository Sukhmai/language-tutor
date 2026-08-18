package review

import "testing"

func TestMasteryScore(t *testing.T) {
	cases := []struct {
		name      string
		stability float64
		want      float64
	}{
		{"no stability yet", 0, 0},
		{"negative (unset column)", -1, 0},
		{"halfway to target", 90, 0.5},
		{"at target", 180, 1},
		{"beyond target clamps to 1", 400, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := MasteryScore(tc.stability); got != tc.want {
				t.Errorf("MasteryScore(%v) = %v, want %v", tc.stability, got, tc.want)
			}
		})
	}
}

func TestStatusFor(t *testing.T) {
	cases := []struct {
		name         string
		reps         int32
		masteryScore float64
		want         string
	}{
		{"never reviewed", 0, 0, "new"},
		{"just started", 3, 0.1, "learning"},
		{"familiar", 3, 0.3, "familiar"},
		{"strong", 5, 0.6, "strong"},
		{"reviewed, mastered", 12, 1, "known"},
		{"at known threshold exactly", 12, 0.8, "known"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := StatusFor(tc.reps, tc.masteryScore); got != tc.want {
				t.Errorf("StatusFor(%v, %v) = %v, want %v", tc.reps, tc.masteryScore, got, tc.want)
			}
		})
	}
}
