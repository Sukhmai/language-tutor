package vocab

import "testing"

func TestBuildOptionsSkipsDuplicateMeanings(t *testing.T) {
	target := DistractorCandidate{Lemma: "correr", Translation: "to run", FrequencyRank: 100, Pos: "VERB"}
	pool := []DistractorCandidate{
		target,
		{Lemma: "andar", Translation: "to run", FrequencyRank: 101, Pos: "VERB"},
		{Lemma: "caminar", Translation: "to walk", FrequencyRank: 102, Pos: "VERB"},
		{Lemma: "saltar", Translation: "to jump", FrequencyRank: 103, Pos: "VERB"},
		{Lemma: "dormir", Translation: "to sleep", FrequencyRank: 104, Pos: "VERB"},
	}

	options, ok := BuildOptions(pool, target, 3)
	if !ok {
		t.Fatal("BuildOptions() returned ok=false")
	}
	if len(options) != 4 {
		t.Fatalf("len(options) = %d, want 4", len(options))
	}

	seen := make(map[string]bool, len(options))
	for _, option := range options {
		if seen[option] {
			t.Fatalf("option %q appeared more than once", option)
		}
		seen[option] = true
	}
	if seen[target.Translation] {
		delete(seen, target.Translation)
	}
	if len(seen) != 3 {
		t.Fatalf("got %d unique distractors, want 3", len(seen))
	}
}
