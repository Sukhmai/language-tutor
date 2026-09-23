package trivia

import (
	"context"
	"strings"
	"testing"

	analyzerv1 "github.com/sukhmai/language-tutor/internal/gen/analyzer/v1"
)

type fakeAnalyzer struct{}

func (fakeAnalyzer) Analyze(_ context.Context, value, _ string) (*analyzerv1.AnalyzeResponse, error) {
	lemmas := map[string]string{"alcanzamos": "alcanzar", "alcanzó": "alcanzar"}
	var tokens []*analyzerv1.AnalyzerToken
	for _, word := range strings.Fields(NormalizeAnswer(value)) {
		lemma := word
		if known := lemmas[word]; known != "" {
			lemma = known
		}
		tokens = append(tokens, &analyzerv1.AnalyzerToken{Surface: word, Lemma: lemma})
	}
	return &analyzerv1.AnalyzeResponse{Tokens: tokens}, nil
}

func validGenerated() Generated {
	return Generated{Target: Target{Lemma: "alcanzar", POS: "VERB", Gloss: "to reach", Band: "frontier"}, Question: Question{AnswerES: "alcanzar", AnswerEN: "to reach", Clues: []string{"Puede referirse a una meta distante.", "A menudo implica esfuerzo continuado.", "Describe la llegada hasta cierto punto.", "Es conseguir un nivel o tocar un límite."}, Explanation: "Expresa llegada o consecución.", ExampleES: "Alcanzamos la cima al mediodía.", ExampleEN: "We reached the summit at noon.", UsageNote: "alcanzar una meta"}}
}

func TestValidatorRejectsInflectedAnswerLeak(t *testing.T) {
	g := validGenerated()
	g.Question.Clues[0] = "Ayer alcanzó una meta difícil."
	if err := (Validator{Analyzer: fakeAnalyzer{}}).Validate(context.Background(), g); err == nil {
		t.Fatal("accepted inflected answer leak")
	}
}
func TestValidatorRequiresConnectedExample(t *testing.T) {
	g := validGenerated()
	g.Question.ExampleES = "La cima estaba lejos."
	if err := (Validator{Analyzer: fakeAnalyzer{}}).Validate(context.Background(), g); err == nil {
		t.Fatal("accepted example without target")
	}
}
func TestValidatorRejectsEnglishClue(t *testing.T) {
	g := validGenerated()
	g.Question.Clues[0] = "It often describes reaching a distant goal."
	if err := (Validator{Analyzer: fakeAnalyzer{}}).Validate(context.Background(), g); err == nil {
		t.Fatal("accepted English clue")
	}
}
func TestContentHashIsStableAndIgnoresID(t *testing.T) {
	a := validGenerated().Question
	b := a
	b.ID = "another"
	if ContentHash(a) != ContentHash(b) {
		t.Fatal("content hash changed with inventory id")
	}
}
