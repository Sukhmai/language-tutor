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

func TestStrongGlossOverlap(t *testing.T) {
	cases := []struct {
		name string
		a    string
		b    string
		want bool
	}{
		{"divertido and gracioso", "entertaining, amusing, funny", "funny, amusing", true},
		{"identical single meaning", "to purchase", "  TO   PURCHASE ", true},
		{"parenthetical labels ignored", "silly (playful, giggly), amusing", "amusing, silly", true},
		{"one shared broad meaning is insufficient", "good, kind", "good, suitable", false},
		{"single meaning does not match one item in a list", "funny", "funny, amusing", false},
		{"no overlap", "entertaining, amusing", "graceful, pleasing", false},
		{"empty gloss", "", "funny", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := StrongGlossOverlap(tc.a, tc.b); got != tc.want {
				t.Errorf("StrongGlossOverlap(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
			}
		})
	}
}
