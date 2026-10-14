package text

import (
	"fmt"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go"
)

func TestRejectsTemperature(t *testing.T) {
	for model, want := range map[string]bool{
		"claude-haiku-4-5":  false,
		"claude-sonnet-4-5": false,
		"claude-sonnet-5-5": true,
		"claude-opus-5-5":   true,
		"claude-fable-5-1":  true,
	} {
		if got := rejectsTemperature(anthropic.Model(model)); got != want {
			t.Errorf("rejectsTemperature(%q) = %v, want %v", model, got, want)
		}
	}
}

func TestPromptLanguage(t *testing.T) {
	for code, want := range map[string]string{"it": "Italian", "de": "German", "en": "English", "xx": "xx"} {
		if got := promptLanguage(code); got != want {
			t.Errorf("promptLanguage(%q) = %q, want %q", code, got, want)
		}
	}
}

func TestGapPromptNamesOutputLanguage(t *testing.T) {
	got := fmt.Sprintf(translateGapPrompt, "English", "French")
	if !strings.Contains(got, "in French -- never in the language of the example") {
		t.Fatalf("gap prompt does not pin the output language:\n%s", got)
	}
	if strings.Contains(got, "%!") {
		t.Fatalf("gap prompt has a formatting error:\n%s", got)
	}
}
