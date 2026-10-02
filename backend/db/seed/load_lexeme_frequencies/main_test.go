package main

import "testing"

func TestRankedRowsUsesLemmaMagnitudeAndPOSShare(t *testing.T) {
	input := []lexemeRow{
		{lemma: "work", pos: "NOUN", share: 0.25},
		{lemma: "work", pos: "VERB", share: 0.75},
		{lemma: "can", pos: "VERB", share: 1},
		{lemma: "unknown", pos: "NOUN", share: 1},
	}
	ranked, skipped := rankedRows(input, map[string]float64{"work": 100, "can": 50})
	if skipped != 1 || len(ranked) != 3 {
		t.Fatalf("got %d ranked rows and %d skipped", len(ranked), skipped)
	}
	want := []struct {
		lemma, pos string
	}{
		{"work", "VERB"}, {"can", "VERB"}, {"work", "NOUN"},
	}
	for i, row := range ranked {
		if row.lemma != want[i].lemma || row.pos != want[i].pos || row.rank != int32(i+1) {
			t.Fatalf("rank %d = %s/%s (%d), want %s/%s", i+1, row.lemma, row.pos, row.rank, want[i].lemma, want[i].pos)
		}
	}
}
