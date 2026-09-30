package review

import (
	"encoding/json"
	"os"
	"testing"
)

// line_cases.json is shared with the frontend's port of CompareLine
// (alignLine in frontend/src/lib/practice/grading.ts), which highlights the
// words behind this verdict. A case added here guards both.
func TestCompareLine(t *testing.T) {
	raw, err := os.ReadFile("testdata/line_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name     string `json:"name"`
		Typed    string `json:"typed"`
		Correct  string `json:"correct"`
		Errors   int    `json:"errors"`
		Accepted bool   `json:"accepted"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			if errors, _ := CompareLine(tc.Typed, tc.Correct); errors != tc.Errors {
				t.Errorf("errors = %d, want %d", errors, tc.Errors)
			}
			if got := LineAccepted(tc.Typed, tc.Correct); got != tc.Accepted {
				t.Errorf("accepted = %v, want %v", got, tc.Accepted)
			}
		})
	}
}
