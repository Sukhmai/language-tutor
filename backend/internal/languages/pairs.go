// Package languages defines the language pairs the product can currently
// offer. A pair is deliberately directional: en->es and es->en are separate
// courses with independent learner state.
package languages

type Pair struct {
	Language       string
	TargetLanguage string
}

var SpanishToEnglish = Pair{Language: "es", TargetLanguage: "en"}
var EnglishToSpanish = Pair{Language: "en", TargetLanguage: "es"}

// SupportedPairs lists the two directional courses offered by the product.
func SupportedPairs() []Pair {
	return []Pair{SpanishToEnglish, EnglishToSpanish}
}

func IsSupported(language, targetLanguage string) bool {
	for _, pair := range SupportedPairs() {
		if pair.Language == language && pair.TargetLanguage == targetLanguage {
			return true
		}
	}
	return false
}
