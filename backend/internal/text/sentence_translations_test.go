package text

import (
	"testing"

	"github.com/sukhmai/language-tutor/internal/db"
)

func TestBuildSentenceSpansAlignsSourceAndTokens(t *testing.T) {
	content := "  Hola mundo. ¿Cómo estás?  "
	tokens := []*db.TextToken{
		{Position: 0, Surface: "Hola", Pos: "INTJ", StartOffset: 2, EndOffset: 6},
		{Position: 1, Surface: "mundo", Pos: "NOUN", StartOffset: 7, EndOffset: 12},
		{Position: 2, Surface: ".", Pos: "PUNCT", StartOffset: 12, EndOffset: 13},
		{Position: 3, Surface: "¿", Pos: "PUNCT", StartOffset: 14, EndOffset: 15},
		{Position: 4, Surface: "Cómo", Pos: "ADV", StartOffset: 15, EndOffset: 19},
		{Position: 5, Surface: "estás", Pos: "VERB", StartOffset: 20, EndOffset: 25},
		{Position: 6, Surface: "?", Pos: "PUNCT", StartOffset: 25, EndOffset: 26},
	}

	got := buildSentenceSpans(content, tokens)
	if len(got) != 2 {
		t.Fatalf("got %d spans, want 2: %#v", len(got), got)
	}
	if got[0].SourceText != "Hola mundo." || got[0].TokenStart != 0 || got[0].TokenEnd != 2 {
		t.Errorf("first span = %#v", got[0])
	}
	if got[1].SourceText != "¿Cómo estás?" || got[1].TokenStart != 3 || got[1].TokenEnd != 6 {
		t.Errorf("second span = %#v", got[1])
	}
}

func TestApplySentenceTranslationsDropsMissingResults(t *testing.T) {
	spans := []sentenceSpan{{Position: 0}, {Position: 1}}
	got := applySentenceTranslations(spans, map[int32]string{1: " How are you? "})
	if len(got) != 1 || got[0].Position != 1 || got[0].Translation != "How are you?" {
		t.Fatalf("translated spans = %#v", got)
	}
}
