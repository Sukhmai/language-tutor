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

// Codes lists the distinct languages that can be learned, in pair order.
func Codes() []string {
	var codes []string
	seen := map[string]bool{}
	for _, pair := range SupportedPairs() {
		if !seen[pair.Language] {
			seen[pair.Language] = true
			codes = append(codes, pair.Language)
		}
	}
	return codes
}

// PairFor resolves the course for content in the given language. When several
// courses teach it, the one that keeps preferredTarget as the gloss language
// wins, so a learner's native language is preserved. ok is false when no
// supported course teaches the language.
func PairFor(language, preferredTarget string) (pair Pair, ok bool) {
	for _, candidate := range SupportedPairs() {
		if candidate.Language != language {
			continue
		}
		if candidate.TargetLanguage == preferredTarget {
			return candidate, true
		}
		if !ok {
			pair, ok = candidate, true
		}
	}
	return pair, ok
}

func IsSupported(language, targetLanguage string) bool {
	for _, pair := range SupportedPairs() {
		if pair.Language == language && pair.TargetLanguage == targetLanguage {
			return true
		}
	}
	return false
}
