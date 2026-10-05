package languages

import "testing"

func TestSupportedPairs(t *testing.T) {
	pairs := SupportedPairs()
	if len(pairs) != 2 || pairs[0] != SpanishToEnglish || pairs[1] != EnglishToSpanish {
		t.Fatalf("SupportedPairs() = %v, want Spanish and English courses", pairs)
	}
	for _, pair := range pairs {
		if !IsSupported(pair.Language, pair.TargetLanguage) {
			t.Fatalf("listed pair %v is not supported", pair)
		}
	}
	if IsSupported("es", "es") || IsSupported("fr", "en") {
		t.Fatal("unsupported language pair was accepted")
	}
}
