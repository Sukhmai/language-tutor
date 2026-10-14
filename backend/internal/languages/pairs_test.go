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
	if _, ok := PairFor("pt", "en"); ok {
		t.Fatal("unsupported language resolved to a course")
	}
	if got := Codes(); !slices.Equal(got, []string{"es", "en", "fr", "de", "it"}) {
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
	if len(pairs) != 8 || pairs[0] != SpanishToEnglish || pairs[1] != EnglishToSpanish {
		t.Fatalf("SupportedPairs() = %v, want eight directional courses", pairs)
	}
	for _, pair := range pairs {
		if !IsSupported(pair.Language, pair.TargetLanguage) {
			t.Fatalf("listed pair %v is not supported", pair)
		}
	}
	if IsSupported("es", "es") || IsSupported("pt", "en") || IsSupported("en", "pt") {
		t.Fatal("unsupported language pair was accepted")
	}
	if !IsSupported("de", "es") || !IsSupported("fr", "de") {
		t.Fatal("non-English pair between supported languages was rejected")
	}
}

func TestEnglishPairs(t *testing.T) {
	want := []Pair{
		SpanishToEnglish, EnglishToSpanish,
		{Language: "fr", TargetLanguage: "en"}, {Language: "en", TargetLanguage: "fr"},
		{Language: "de", TargetLanguage: "en"}, {Language: "en", TargetLanguage: "de"},
		{Language: "it", TargetLanguage: "en"}, {Language: "en", TargetLanguage: "it"},
	}
	if got := SupportedPairs(); !slices.Equal(got, want) {
		t.Fatalf("SupportedPairs() = %v, want %v", got, want)
	}
	if got := Codes(); !slices.Equal(got, []string{"es", "en", "fr", "de", "it"}) {
		t.Fatalf("Codes() = %v", got)
	}
	for _, language := range []string{"fr", "de", "it"} {
		if !IsSupported(language, "en") || !IsSupported("en", language) {
			t.Errorf("English pair for %s is missing", language)
		}
		if pair, ok := PairFor("en", language); !ok || pair.TargetLanguage != language {
			t.Errorf("PairFor(en, %s) = %v, %v", language, pair, ok)
		}
		if pair, ok := PairFor(language, "es"); !ok || pair.TargetLanguage != "es" {
			t.Errorf("PairFor(%s, es) = %v, %v; a Spanish speaker should get Spanish glosses", language, pair, ok)
		}
	}
}

func TestDetectExtraLanguages(t *testing.T) {
	tests := []struct{ code, sample string }{
		{"fr", "Je suis dans cette maison avec elle et nous avons parlé quand ils sont arrivés. Elle est avec nous dans cette maison mais ils sont déjà partis. "},
		{"de", "Ich bin mit der Familie in einem Haus und wir haben uns schon lange nicht gesehen. Sie sind auch hier aber wir werden dann nach Hause gehen. "},
		{"it", "Sono nella casa con gli amici e abbiamo parlato della città. Questo è molto bello perché siamo ancora insieme e quella sera erano tutti contenti. "},
	}
	for _, tc := range tests {
		t.Run(tc.code, func(t *testing.T) {
			got, confidence := DetectText(strings.Repeat(tc.sample, 3))
			if got != tc.code {
				t.Fatalf("DetectText = %q (%.2f), want %q", got, confidence, tc.code)
			}
		})
	}
}
