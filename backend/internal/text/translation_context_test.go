package text

import (
	"strings"
	"testing"
)

func TestTranslationContextUsesNeighbouringSentences(t *testing.T) {
	content := "La primera oración prepara el contexto. " +
		"La segunda contiene banco, que puede tener varios sentidos. " +
		"La tercera confirma que hablamos de dinero. " +
		"La cuarta no debe estar incluida."
	start := int32(strings.Index(content, "banco"))
	end := start + int32(len([]rune("banco")))

	got := translationContext(content, start, end)
	want := "La primera oración prepara el contexto. " +
		"La segunda contiene banco, que puede tener varios sentidos. " +
		"La tercera confirma que hablamos de dinero."
	if got != want {
		t.Errorf("translationContext() = %q, want %q", got, want)
	}
}
