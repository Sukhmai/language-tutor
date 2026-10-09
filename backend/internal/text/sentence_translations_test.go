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
	got := applySentenceTranslations(spans, map[int32]SentenceResult{1: {Translation: " How are you? "}})
	if len(got) != 1 || got[0].Position != 1 || got[0].Translation != "How are you?" {
		t.Fatalf("translated spans = %#v", got)
	}
}

func words(positions ...int32) []TranslateSentenceWord {
	out := make([]TranslateSentenceWord, len(positions))
	for i, p := range positions {
		out[i] = TranslateSentenceWord{Position: p}
	}
	return out
}

func TestAlignChunksResolvesOffsetsAndAllowsReordering(t *testing.T) {
	// "Ayer compré una casa roja" -> "I bought a red house yesterday"
	translation := "I bought a red house yesterday"
	got := alignChunks(words(0, 1, 2, 3, 4), translation, []RawChunk{
		{TokenStart: 0, TokenEnd: 0, Target: "yesterday"},
		{TokenStart: 1, TokenEnd: 1, Target: "I bought"},
		{TokenStart: 2, TokenEnd: 4, Target: "a red house"},
	})
	want := []translationChunk{
		{0, 0, 21, 30},
		{1, 1, 0, 8},
		{2, 4, 9, 20},
	}
	if len(got) != len(want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("chunk %d = %#v, want %#v", i, got[i], want[i])
		}
	}
}

func TestAlignChunksCountsCodepointsNotBytes(t *testing.T) {
	got := alignChunks(words(0, 1), "¿Cómo estás?", []RawChunk{
		{TokenStart: 0, TokenEnd: 0, Target: "¿Cómo"},
		{TokenStart: 1, TokenEnd: 1, Target: "estás"},
	})
	if len(got) != 2 || got[1].TargetStart != 6 || got[1].TargetEnd != 11 {
		t.Fatalf("got %#v", got)
	}
}

func TestAlignChunksRepeatedTargetTakesNextFreeOccurrence(t *testing.T) {
	got := alignChunks(words(0, 1), "the cat and the dog", []RawChunk{
		{TokenStart: 0, TokenEnd: 0, Target: "the"},
		{TokenStart: 1, TokenEnd: 1, Target: "the"},
	})
	if len(got) != 2 || got[0].TargetStart != 0 || got[1].TargetStart != 12 {
		t.Fatalf("got %#v", got)
	}
}

func TestAlignChunksRejectsBrokenAlignments(t *testing.T) {
	cases := map[string][]RawChunk{
		"gap in source":  {{0, 0, "a"}, {2, 2, "c"}},
		"uncovered tail": {{0, 1, "a b"}},
		"overlap":        {{0, 1, "a b"}, {1, 2, "c"}},
		"out of order":   {{1, 2, "b c"}, {0, 0, "a"}},
		"unknown token":  {{0, 0, "a"}, {1, 9, "b c"}},
		"target missing": {{0, 0, "a"}, {1, 2, "zzz"}},
		"empty target":   {{0, 0, "a"}, {1, 2, "  "}},
		"reused target":  {{0, 1, "a b"}, {2, 2, "b"}},
	}
	for name, raw := range cases {
		if got := alignChunks(words(0, 1, 2), "a b c", raw); got != nil {
			t.Errorf("%s: got %#v, want nil", name, got)
		}
	}
	if got := alignChunks(nil, "a", []RawChunk{{0, 0, "a"}}); got != nil {
		t.Errorf("no words: got %#v", got)
	}
}
