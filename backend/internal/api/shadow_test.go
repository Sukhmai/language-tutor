package api

import (
	"testing"

	"github.com/sukhmai/language-tutor/internal/text"
)

func TestShadowWordsToProtoCarriesTimings(t *testing.T) {
	words := []text.ScoredWord{
		{Surface: "hola", Score: 91, ErrorType: "none", StartMillis: 120, DurationMillis: 300},
		{Surface: "mundo", Score: 40, ErrorType: "mispronunciation", StartMillis: 460, DurationMillis: 220,
			Phonemes: []text.ScoredPhoneme{{Symbol: "m", Score: 30}}},
	}

	got := shadowWordsToProto(words)
	if len(got) != 2 {
		t.Fatalf("shadowWordsToProto returned %d words, want 2", len(got))
	}
	if got[0].StartMillis != 120 || got[0].DurationMillis != 300 {
		t.Errorf("word 0 timings = (%d, %d), want (120, 300)", got[0].StartMillis, got[0].DurationMillis)
	}
	if got[1].StartMillis != 460 || got[1].DurationMillis != 220 {
		t.Errorf("word 1 timings = (%d, %d), want (460, 220)", got[1].StartMillis, got[1].DurationMillis)
	}
	if len(got[1].Phonemes) != 1 || got[1].Phonemes[0].Phoneme != "m" {
		t.Errorf("word 1 phonemes = %#v, want one 'm'", got[1].Phonemes)
	}
}
