package text

import (
	"reflect"
	"testing"
)

func TestAudioLanguageDecision(t *testing.T) {
	tests := []struct {
		name       string
		transcript DiarizedTranscript
		want       string
		options    []string
		ask        bool
	}{
		{"clear Italian Bella Ciao", DiarizedTranscript{Language: "it", LanguageConfidence: 0.7549, LanguageCandidates: []LanguageCandidate{{"it", 0.755}, {"es", 0.048}}}, "it", []string{"it", "es"}, false},
		{"borderline mixed", DiarizedTranscript{Language: "en", LanguageCandidates: []LanguageCandidate{{"en", 0.8}, {"it", 0.15}}}, "en", []string{"en", "it"}, true},
		{"below cutoff", DiarizedTranscript{Language: "de", LanguageCandidates: []LanguageCandidate{{"de", 0.984}, {"en", 0.149}}}, "de", []string{"de", "en"}, false},
		{"ranked candidate overrides global", DiarizedTranscript{Language: "en", LanguageCandidates: []LanguageCandidate{{"en", 0.261}, {"es", 0.733}}}, "es", []string{"es", "en"}, true},
		{"no detection", DiarizedTranscript{}, "", []string{}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, options, ask := audioLanguageDecision(&tt.transcript)
			if got != tt.want || !reflect.DeepEqual(options, tt.options) || ask != tt.ask {
				t.Fatalf("got (%q, %v, %v), want (%q, %v, %v)", got, options, ask, tt.want, tt.options, tt.ask)
			}
		})
	}
}
