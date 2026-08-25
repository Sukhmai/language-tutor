package api

import "testing"

func TestCanonicalVocabPOS(t *testing.T) {
	tests := []struct {
		name string
		pos  string
		want string
	}{
		{name: "auxiliary uses the verb lexeme", pos: "AUX", want: "VERB"},
		{name: "ordinary POS is unchanged", pos: "NOUN", want: "NOUN"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := canonicalVocabPOS(tt.pos); got != tt.want {
				t.Fatalf("canonicalVocabPOS(%q) = %q, want %q", tt.pos, got, tt.want)
			}
		})
	}
}
