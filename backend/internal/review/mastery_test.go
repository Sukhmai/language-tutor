package review

import "testing"

func TestStatusFor(t *testing.T) {
	cases := []struct {
		name         string
		isNew        bool
		masteryScore float64
		want         string
	}{
		{"never reviewed", true, 0, "new"},
		{"just started", false, 0.1, "learning"},
		{"assessment estimate remains learning", false, 0.59, "learning"},
		{"familiar threshold", false, 0.6, "familiar"},
		{"upper familiar band", false, 0.74, "familiar"},
		{"strong threshold", false, 0.75, "strong"},
		{"below known threshold", false, 0.89, "strong"},
		{"reviewed, mastered", false, 1, "known"},
		{"at known threshold exactly", false, 0.9, "known"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := StatusFor(tc.masteryScore, tc.isNew); got != tc.want {
				t.Errorf("StatusFor(%v, %v) = %v, want %v", tc.masteryScore, tc.isNew, got, tc.want)
			}
		})
	}
}
