package languages

import "testing"

func TestEnglishToSpanishRequiresExplicitEnablement(t *testing.T) {
	t.Setenv("EN_ES_ENABLED", "")
	if IsSupported("en", "es") {
		t.Fatal("English to Spanish unexpectedly enabled by default")
	}
	t.Setenv("EN_ES_ENABLED", "true")
	if !IsSupported("en", "es") {
		t.Fatal("English to Spanish not enabled by EN_ES_ENABLED")
	}
	if IsSupported("es", "es") {
		t.Fatal("unsupported same-language pair was accepted")
	}
}
