package trivia

import "testing"

func TestSpanishOnlyMatch(t *testing.T) {
	q := Question{AnswerES: "el bolígrafo", AnswerEN: "pen", Aliases: []string{"lapicero"}}
	tests := []struct {
		answer, match string
		correct       bool
	}{{"BOLIGRAFO!", "exact", true}, {"lapicero", "variant", true}, {"boligrafp", "fuzzy", true}, {"pen", "none", false}, {"the pen", "none", false}, {"the bolígrafo", "none", false}, {"lápiz", "none", false}}
	for _, tc := range tests {
		got, match := MatchAnswer(q, tc.answer)
		if got != tc.correct || match != tc.match {
			t.Errorf("%q=%v/%s want %v/%s", tc.answer, got, match, tc.correct, tc.match)
		}
	}
}

func TestShortAnswersDoNotFuzzyMatch(t *testing.T) {
	q := Question{AnswerES: "oro", AnswerEN: "gold"}
	if ok, _ := MatchAnswer(q, "ora"); ok {
		t.Fatal("short answer received fuzzy match")
	}
}

func TestAdjudicateSurvivalOutcomes(t *testing.T) {
	q := Question{AnswerES: "camino", AnswerEN: "path"}
	for _, tc := range []struct{ kind, answer, result string }{{"answer", "camino", "correct"}, {"answer", "path", "incorrect"}, {"timeout", "camino", "timeout"}, {"no_buzz", "", "no_buzz"}} {
		result, _, _ := Adjudicate(q, tc.kind, tc.answer, 1)
		if result != tc.result {
			t.Errorf("%s=%s want %s", tc.kind, result, tc.result)
		}
	}
}
