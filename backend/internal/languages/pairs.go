// Package languages defines the language pairs the product can offer. A pair
// is directional: each direction has independent learner state.
package languages

import "slices"

type Pair struct {
	Language       string
	TargetLanguage string
}

var SpanishToEnglish = Pair{Language: "es", TargetLanguage: "en"}
var EnglishToSpanish = Pair{Language: "en", TargetLanguage: "es"}

// SupportedPairs lists the courses currently offered by the product.
func SupportedPairs() []Pair {
	pairs := []Pair{SpanishToEnglish, EnglishToSpanish}
	for _, language := range []string{"fr", "de", "it"} {
		pairs = append(pairs, Pair{Language: language, TargetLanguage: "en"}, Pair{Language: "en", TargetLanguage: language})
	}
	return pairs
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
	if IsSupported(language, preferredTarget) {
		return Pair{Language: language, TargetLanguage: preferredTarget}, true
	}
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

// IsSupported reports whether content in language can be glossed in
// targetLanguage. Any two distinct supported languages qualify: the gloss
// language is the learner's native language, which need not be English.
func IsSupported(language, targetLanguage string) bool {
	return language != targetLanguage && slices.Contains(Codes(), language) && slices.Contains(Codes(), targetLanguage)
}
