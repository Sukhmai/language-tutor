package review

import (
	"encoding/json"
	"os"
	"testing"
)

// compare_cases.json is shared with the frontend's TypeScript port of
// Compare (frontend/src/lib/practice/grading.test.ts), which grades answers
// client-side for instant feedback. A case added here guards both.
func TestCompare(t *testing.T) {
	raw, err := os.ReadFile("testdata/compare_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name    string `json:"name"`
		Typed   string `json:"typed"`
		Correct string `json:"correct"`
		Want    string `json:"want"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	results := map[string]CheckResult{"exact": Exact, "close": Close, "incorrect": Incorrect}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			want, ok := results[tc.Want]
			if !ok {
				t.Fatalf("unknown want %q", tc.Want)
			}
			if got := Compare(tc.Typed, tc.Correct); got != want {
				t.Errorf("Compare(%q, %q) = %v, want %v", tc.Typed, tc.Correct, got, want)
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
