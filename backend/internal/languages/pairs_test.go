package languages

import (
	"slices"
	"strings"
	"testing"
)

func TestPairFor(t *testing.T) {
	if pair, ok := PairFor("es", "en"); !ok || pair != SpanishToEnglish {
		t.Fatalf("PairFor(es, en) = %v, %v", pair, ok)
	}
	if pair, ok := PairFor("en", "es"); !ok || pair != EnglishToSpanish {
		t.Fatalf("PairFor(en, es) = %v, %v", pair, ok)
	}
	// Only one course teaches each language, so a mismatched preference
	// still resolves to it.
	if pair, ok := PairFor("es", "es"); !ok || pair != SpanishToEnglish {
		t.Fatalf("PairFor(es, es) = %v, %v", pair, ok)
	}
	if _, ok := PairFor("fr", "en"); ok {
		t.Fatal("unsupported language resolved to a course")
	}
	if got := Codes(); !slices.Equal(got, []string{"es", "en"}) {
		t.Fatalf("Codes() = %v", got)
	}
}

func TestDetectText(t *testing.T) {
	spanish := strings.Repeat("Ayer fui al mercado con mi hermana y compramos las verduras que necesitábamos para la cena de esta noche. ", 3)
	english := strings.Repeat("Yesterday I went to the market with my sister and we bought the vegetables that we needed for the dinner. ", 3)
	tests := []struct {
		name, sample, want string
	}{
		{"spanish", spanish, "es"},
		{"english", english, "en"},
		{"too short", "Hola, ¿cómo estás?", ""},
		{"empty", "", ""},
		{"evenly mixed", spanish + english, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, confidence := DetectText(tc.sample)
			if got != tc.want {
				t.Fatalf("DetectText = %q (%.2f), want %q", got, confidence, tc.want)
			}
			if (got == "") != (confidence == 0) {
				t.Fatalf("confidence %.2f inconsistent with language %q", confidence, got)
			}
		})
	}
}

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
