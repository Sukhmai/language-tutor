package seedcli

import "testing"

func TestParseReferenceArtifactNames(t *testing.T) {
	tests := []struct {
		name string
		kind Kind
		args []string
		path string
	}{
		{"legacy Spanish frequency", LemmaFrequency, nil, "../data/es_lemma_freq.csv"},
		{"English frequency", LemmaFrequency, []string{"-language", "en"}, "../data/en_lemma_freq.csv"},
		{"legacy Spanish senses", LemmaSenses, nil, "../data/es_lemma_senses.csv"},
		{"legacy Spanish probe lexemes", ProbeLexemes, nil, "../data/es_probe_lexemes.csv"},
		{"English probe lexemes", ProbeLexemes, []string{"-language", "en"}, "../data/en_probe_lexemes.csv"},
		{"English pseudowords", LemmaPseudowords, []string{"-language", "en", "-file", "tmp/reference/en_lemma_pseudowords.csv"}, "tmp/reference/en_lemma_pseudowords.csv"},
		{"English to Spanish senses", LemmaSenses, []string{"-language", "en", "-target-language", "es"}, "../data/en_es_lemma_senses.csv"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseReference(tt.args, tt.kind)
			if err != nil {
				t.Fatal(err)
			}
			if got.CSVPath != tt.path {
				t.Fatalf("CSVPath = %q, want %q", got.CSVPath, tt.path)
			}
		})
	}
}

func TestParseReferenceRejectsWrongLanguageArtifact(t *testing.T) {
	_, err := ParseReference([]string{"-language", "en", "-target-language", "es", "-file", "../data/es_lemma_senses.csv"}, LemmaSenses)
	if err == nil {
		t.Fatal("accepted Spanish senses as English to Spanish")
	}
}

func TestParseReferenceRejectsWrongLanguageProbeArtifact(t *testing.T) {
	_, err := ParseReference([]string{"-language", "en", "-file", "../data/es_probe_lexemes.csv"}, ProbeLexemes)
	if err == nil {
		t.Fatal("accepted Spanish probe lexemes as English")
	}
}
