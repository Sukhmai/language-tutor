package main

import "testing"

func TestStableSenseKeyIgnoresPresentationOnlyWhitespaceAndCase(t *testing.T) {
	want := stableSenseKey("es", "novia", "NOUN", "Bride (Wedding)")
	got := stableSenseKey("es", "novia", "NOUN", "  bride   (wedding) ")
	if got != want {
		t.Fatalf("presentation-only changes produced different keys: %q != %q", got, want)
	}
}

func TestStableSenseKeyIncludesLexemeAndMeaning(t *testing.T) {
	base := stableSenseKey("es", "novia", "NOUN", "girlfriend")
	for name, key := range map[string]string{
		"meaning":        stableSenseKey("es", "novia", "NOUN", "bride"),
		"part-of-speech": stableSenseKey("es", "novia", "PROPN", "girlfriend"),
		"lemma":          stableSenseKey("es", "novio", "NOUN", "girlfriend"),
		"language":       stableSenseKey("fr", "novia", "NOUN", "girlfriend"),
	} {
		if key == base {
			t.Fatalf("changing %s did not change the stable key", name)
		}
	}
}
