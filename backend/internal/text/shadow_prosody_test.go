package text

import (
	"math"
	"testing"

	"github.com/sukhmai/language-tutor/internal/db"
)

func nativeRows(durations ...int32) []*db.GetTextTokenAudioTimingsInRangeRow {
	rows := make([]*db.GetTextTokenAudioTimingsInRangeRow, len(durations))
	var t int32
	for i, d := range durations {
		rows[i] = &db.GetTextTokenAudioTimingsInRangeRow{Position: int32(i), StartMillis: t, EndMillis: t + d}
		t += d + 50
	}
	return rows
}

func learnerWords(durations ...int) []wordTiming {
	w := make([]wordTiming, len(durations))
	start := 0
	for i, d := range durations {
		w[i] = wordTiming{startMs: start, durMs: d, errorType: "none"}
		start += d + 50
	}
	return w
}

func TestScoreRhythmMatchedDelivery(t *testing.T) {
	native := nativeRows(300, 500, 200, 400)
	learner := learnerWords(300, 500, 200, 400)

	pace, rhythm := scoreRhythm(native, learner)
	if math.Abs(pace-1) > 1e-9 {
		t.Errorf("pace = %v, want 1", pace)
	}
	if rhythm < 99 {
		t.Errorf("rhythm = %v, want ~100 for an identical profile", rhythm)
	}
}

func TestScoreRhythmUniformlySlowerKeepsRhythmButRaisesPace(t *testing.T) {
	native := nativeRows(300, 500, 200, 400)
	learner := learnerWords(600, 1000, 400, 800) // 2x every word

	pace, rhythm := scoreRhythm(native, learner)
	if math.Abs(pace-2) > 0.05 {
		t.Errorf("pace = %v, want ~2", pace)
	}
	if rhythm < 99 {
		t.Errorf("rhythm = %v, want ~100 (same shape, just slower)", rhythm)
	}
}

func TestScoreRhythmInvertedProfileScoresLow(t *testing.T) {
	native := nativeRows(200, 200, 200, 900)
	learner := learnerWords(900, 200, 200, 200) // stresses the wrong word

	_, rhythm := scoreRhythm(native, learner)
	if rhythm > 40 {
		t.Errorf("rhythm = %v, want low for a mismatched profile", rhythm)
	}
}

func TestScoreRhythmDropsInsertions(t *testing.T) {
	native := nativeRows(300, 500, 200)
	learner := []wordTiming{
		{durMs: 300, errorType: "none"},
		{durMs: 999, errorType: "insertion"}, // a stray word, must not shift the alignment
		{durMs: 500, errorType: "none"},
		{durMs: 200, errorType: "none"},
	}
	pace, rhythm := scoreRhythm(native, learner)
	if math.Abs(pace-1) > 1e-9 {
		t.Errorf("pace = %v, want 1 after dropping the insertion", pace)
	}
	if rhythm < 99 {
		t.Errorf("rhythm = %v, want ~100", rhythm)
	}
}

func TestParseAzureWordTimings(t *testing.T) {
	words, err := parseAzureWordTimings([]byte(azureDetailedBody))
	if err != nil {
		t.Fatalf("parseAzureWordTimings: %v", err)
	}
	if len(words) != 2 {
		t.Fatalf("got %d words, want 2", len(words))
	}
	if words[0].surface != "hola" || words[0].startMs != 300 || words[0].durMs != 400 || words[0].errorType != "none" {
		t.Errorf("word[0] = %+v", words[0])
	}
	if words[1].errorType != "mispronunciation" {
		t.Errorf("word[1] error type = %q", words[1].errorType)
	}
}
