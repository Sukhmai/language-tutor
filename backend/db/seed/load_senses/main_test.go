package main

import "testing"

func TestStableSenseKeyIgnoresPresentationOnlyWhitespaceAndCase(t *testing.T) {
	want := stableSenseKey("es", "en", "novia", "NOUN", "Bride (Wedding)")
	got := stableSenseKey("es", "en", "novia", "NOUN", "  bride   (wedding) ")
	if got != want {
		t.Fatalf("presentation-only changes produced different keys: %q != %q", got, want)
	}
}

func TestStableSenseKeyIncludesLexemeAndMeaning(t *testing.T) {
	base := stableSenseKey("es", "en", "novia", "NOUN", "girlfriend")
	for name, key := range map[string]string{
		"meaning":         stableSenseKey("es", "en", "novia", "NOUN", "bride"),
		"part-of-speech":  stableSenseKey("es", "en", "novia", "PROPN", "girlfriend"),
		"lemma":           stableSenseKey("es", "en", "novio", "NOUN", "girlfriend"),
		"source language": stableSenseKey("fr", "en", "novia", "NOUN", "girlfriend"),
		"target language": stableSenseKey("es", "fr", "novia", "NOUN", "girlfriend"),
	} {
		if key == base {
			t.Fatalf("changing %s did not change the stable key", name)
		}
	}
}
