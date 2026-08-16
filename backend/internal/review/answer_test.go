package review

import "testing"

func TestCompare(t *testing.T) {
	cases := []struct {
		name    string
		typed   string
		correct string
		want    CheckResult
	}{
		{"exact match", "hablé", "hablé", Exact},
		{"accent dropped", "hable", "hablé", Close},
		{"case differs", "Hablé", "hablé", Close},
		{"single typo", "hbaló", "habló", Close},
		{"wrong conjugation", "hablo", "hablé", Incorrect},
		{"completely wrong word", "come", "hablé", Incorrect},
		{"ñ is not an accented n", "ano", "año", Incorrect},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Compare(tc.typed, tc.correct); got != tc.want {
				t.Errorf("Compare(%q, %q) = %v, want %v", tc.typed, tc.correct, got, tc.want)
			}
		})
	}
}
