package ask

import (
	"errors"
	"strings"
	"testing"

	"github.com/sukhmai/language-tutor/internal/db"
)

// "Ya se me hace tarde para el trabajo." — rune offsets line up with byte
// offsets here since every character is ASCII.
func sampleText() (*db.Text, []*db.TextToken) {
	text := &db.Text{
		Content:        "Ya se me hace tarde para el trabajo.",
		Language:       "es",
		TargetLanguage: "en",
		Source:         "paste",
	}
	tokens := []*db.TextToken{
		{Position: 0, Surface: "Ya", Lemma: "ya", Pos: "ADV", StartOffset: 0, EndOffset: 2},
		{Position: 1, Surface: "se", Lemma: "se", Pos: "PRON", StartOffset: 3, EndOffset: 5},
		{Position: 2, Surface: "me", Lemma: "yo", Pos: "PRON", Person: "1", Number: "Sing", StartOffset: 6, EndOffset: 8},
		{
			Position: 3, Surface: "hace", Lemma: "hacer", Pos: "VERB",
			Tense: "Pres", Mood: "Ind", Person: "3", Number: "Sing",
			FrequencyRank: 40, Translation: "makes", AltTranslations: []string{"does"},
			StartOffset: 9, EndOffset: 13,
		},
		{
			Position: 4, Surface: "tarde", Lemma: "tarde", Pos: "ADV",
			FrequencyRank: 380, Translation: "late",
			StartOffset: 14, EndOffset: 19,
		},
		{Position: 5, Surface: "para", Lemma: "para", Pos: "ADP", StartOffset: 20, EndOffset: 24},
		{Position: 6, Surface: "el", Lemma: "el", Pos: "DET", StartOffset: 25, EndOffset: 27},
		{Position: 7, Surface: "trabajo", Lemma: "trabajo", Pos: "NOUN", StartOffset: 28, EndOffset: 35},
		{Position: 8, Surface: ".", Lemma: ".", Pos: "PUNCT", StartOffset: 35, EndOffset: 36},
	}
	return text, tokens
}

func TestBuildContextBlock(t *testing.T) {
	text, tokens := sampleText()

	got, err := BuildContextBlock(text, tokens, nil, 3, 4)
	if err != nil {
		t.Fatalf("BuildContextBlock: %v", err)
	}

	for _, want := range []string{
		"language: es",
		"explanation_language: en",
		`phrase: "hace tarde"`,
		`sentence: "Ya se me hace tarde para el trabajo."`,
		"surface: hace  lemma: hacer  pos: VERB  morph: Tense=Pres|Mood=Ind|Person=3|Number=Sing  freq_rank: 40  senses: makes; does",
		"surface: tarde  lemma: tarde  pos: ADV  morph: —  freq_rank: 380  senses: late",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("context block missing %q\n---\n%s\n---", want, got)
		}
	}
}

func TestBuildContextBlockUsesSentenceTranslationsWhenPresent(t *testing.T) {
	text, tokens := sampleText()
	sents := []*db.TextSentenceTranslation{
		{Position: 0, TokenStart: 0, TokenEnd: 8, SourceText: "Ya se me hace tarde para el trabajo."},
	}
	got, err := BuildContextBlock(text, tokens, sents, 3, 3)
	if err != nil {
		t.Fatalf("BuildContextBlock: %v", err)
	}
	if !strings.Contains(got, `sentence: "Ya se me hace tarde para el trabajo."`) {
		t.Errorf("expected sentence from translation row\n%s", got)
	}
}

func TestBuildContextBlockRejectsPunctuationOnlySelection(t *testing.T) {
	text, tokens := sampleText()
	if _, err := BuildContextBlock(text, tokens, nil, 8, 8); !errors.Is(err, ErrEmptySelection) {
		t.Fatalf("want ErrEmptySelection, got %v", err)
	}
}

func TestBuildContextBlockRejectsOutOfRange(t *testing.T) {
	text, tokens := sampleText()
	if _, err := BuildContextBlock(text, tokens, nil, 3, 99); err == nil {
		t.Fatal("want error for out-of-range token position")
	}
}
