// Package languages defines the language pairs the product can currently
// offer. A pair is deliberately directional: en->es and es->en are separate
// courses with independent learner state.
package languages

import (
	"os"
	"strings"
)

type Pair struct {
	Language       string
	TargetLanguage string
}

var SpanishToEnglish = Pair{Language: "es", TargetLanguage: "en"}
var EnglishToSpanish = Pair{Language: "en", TargetLanguage: "es"}

// SupportedPairs always includes the launched Spanish course. English is
// opt-in until English vocabulary, sense, and onboarding datasets are
// provisioned. This avoids accepting a pair that the downstream product
// cannot yet serve completely.
func SupportedPairs() []Pair {
	pairs := []Pair{SpanishToEnglish}
	if enabled(os.Getenv("EN_ES_ENABLED")) {
		pairs = append(pairs, EnglishToSpanish)
	}
	return pairs
}

func IsSupported(language, targetLanguage string) bool {
	for _, pair := range SupportedPairs() {
		if pair.Language == language && pair.TargetLanguage == targetLanguage {
			return true
		}
	}
	return false
}

func enabled(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}
