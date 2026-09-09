package text

import (
	"strings"
	"testing"

	"github.com/sukhmai/language-tutor/internal/db"
)

func TestFormatDiarizedTurnsPreservesWordsAndSplitsLongTurns(t *testing.T) {
	long := strings.Repeat("Una frase corta. ", maxParagraphSentences+1)
	turns := []*db.TextTranscriptTurn{
		{Speaker: 1, Content: long},
		{Speaker: 2, Content: "Respuesta breve."},
	}

	got := formatDiarizedTurns(turns)
	if strings.Join(strings.Fields(got), " ") != strings.Join(strings.Fields(long+" Respuesta breve."), " ") {
		t.Fatalf("formatter changed transcript words: %q", got)
	}
	paragraphs := strings.Split(got, "\n\n")
	if got, want := len(paragraphs), 3; got != want {
		t.Fatalf("paragraphs = %d, want %d: %q", got, want, paragraphs)
	}
	if got := paragraphs[len(paragraphs)-1]; got != "Respuesta breve." {
		t.Errorf("speaker boundary paragraph = %q, want response", got)
	}
}

func TestSplitTurnIntoParagraphsDoesNotSplitAtWordLimitMidSentence(t *testing.T) {
	text := strings.Repeat("palabra ", maxParagraphWords) + "final. Segunda frase."

	paragraphs := splitTurnIntoParagraphs(text)
	if got, want := len(paragraphs), 2; got != want {
		t.Fatalf("paragraphs = %d, want %d: %q", got, want, paragraphs)
	}
	if got, want := paragraphs[0], strings.TrimSpace(strings.Repeat("palabra ", maxParagraphWords))+" final."; got != want {
		t.Errorf("first paragraph = %q, want complete sentence %q", got, want)
	}
	if got, want := paragraphs[1], "Segunda frase."; got != want {
		t.Errorf("second paragraph = %q, want %q", got, want)
	}
}

func TestSplitTurnIntoParagraphsDoesNotUseEarlierSentenceToSplitMidSentence(t *testing.T) {
	longSentence := strings.TrimSpace(strings.Repeat("palabra ", maxParagraphWords)) + " final."
	text := "Primera frase. " + longSentence + " Última frase."

	paragraphs := splitTurnIntoParagraphs(text)
	if got, want := len(paragraphs), 2; got != want {
		t.Fatalf("paragraphs = %d, want %d: %q", got, want, paragraphs)
	}
	if got, want := paragraphs[0], "Primera frase. "+longSentence; got != want {
		t.Errorf("first paragraph = %q, want complete sentences %q", got, want)
	}
	if got, want := paragraphs[1], "Última frase."; got != want {
		t.Errorf("second paragraph = %q, want %q", got, want)
	}
}

func TestFormatDiarizedTurnsDoesNotSplitSameSpeakerUtteranceMidSentence(t *testing.T) {
	turns := []*db.TextTranscriptTurn{
		{Speaker: 1, Content: "Esta oración continúa"},
		{Speaker: 1, Content: "después de una pausa."},
	}

	if got, want := formatDiarizedTurns(turns), "Esta oración continúa después de una pausa."; got != want {
		t.Errorf("formatted transcript = %q, want %q", got, want)
	}
}

func TestFormatDiarizedTurnsSplitsAtSpeakerChange(t *testing.T) {
	turns := []*db.TextTranscriptTurn{
		{Speaker: 1, Content: "Una pregunta."},
		{Speaker: 2, Content: "Una respuesta."},
	}

	if got, want := formatDiarizedTurns(turns), "Una pregunta.\n\nUna respuesta."; got != want {
		t.Errorf("formatted transcript = %q, want %q", got, want)
	}
}
