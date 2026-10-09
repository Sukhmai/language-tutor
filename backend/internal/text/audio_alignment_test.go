package text

import (
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/db"
)

func TestAlignTranscriptWordsSkipsPunctuationAndMatchesSpokenWords(t *testing.T) {
	tokens := []*db.TextToken{
		{ID: testUUID(1), Surface: "¡", Position: 0},
		{ID: testUUID(2), Surface: "Hola", Position: 1},
		{ID: testUUID(3), Surface: ",", Position: 2},
		{ID: testUUID(4), Surface: "mundo", Position: 3},
		{ID: testUUID(5), Surface: "!", Position: 4},
	}
	words := []*db.AudioTranscriptWord{
		{Surface: "hola", StartMillis: 100, EndMillis: 420, Confidence: .98},
		{Surface: "mundo", StartMillis: 500, EndMillis: 900, Confidence: .97},
	}

	got := alignTranscriptWords(tokens, words)
	if len(got) != 2 {
		t.Fatalf("got %d timings, want 2", len(got))
	}
	if got[0].TokenID != tokens[1].ID || got[0].StartMillis != 100 || got[0].EndMillis != 420 {
		t.Fatalf("first timing = %#v, want hola timing", got[0])
	}
	if got[1].TokenID != tokens[3].ID || got[1].StartMillis != 500 || got[1].EndMillis != 900 {
		t.Fatalf("second timing = %#v, want mundo timing", got[1])
	}
}

func TestAlignTranscriptWordsRecoversFromOneUnmatchedWord(t *testing.T) {
	tokens := []*db.TextToken{
		{ID: testUUID(1), Surface: "Buenos"},
		{ID: testUUID(2), Surface: "días"},
	}
	words := []*db.AudioTranscriptWord{
		{Surface: "eh", StartMillis: 0, EndMillis: 80},
		{Surface: "buenos", StartMillis: 90, EndMillis: 300},
		{Surface: "días", StartMillis: 310, EndMillis: 520},
	}

	got := alignTranscriptWords(tokens, words)
	if len(got) != 2 || got[0].StartMillis != 90 || got[1].EndMillis != 520 {
		t.Fatalf("timings = %#v, want both lexical words after filler", got)
	}
}

func TestAlignTranscriptWordsSplitsOneWordAcrossContractionTokens(t *testing.T) {
	tokens := []*db.TextToken{
		{ID: testUUID(1), Surface: "We"}, {ID: testUUID(2), Surface: "'ve"},
		{ID: testUUID(3), Surface: "known"},
		{ID: testUUID(4), Surface: "gon"}, {ID: testUUID(5), Surface: "na"},
		{ID: testUUID(6), Surface: "do"}, {ID: testUUID(7), Surface: "n't"},
	}
	words := []*db.AudioTranscriptWord{
		{Surface: "We\u2019ve", StartMillis: 0, EndMillis: 500},
		{Surface: "known", StartMillis: 500, EndMillis: 900},
		{Surface: "gonna", StartMillis: 1000, EndMillis: 1500},
		{Surface: "don't", StartMillis: 1500, EndMillis: 2000},
	}

	got := alignTranscriptWords(tokens, words)
	if len(got) != len(tokens) {
		t.Fatalf("got %d timings, want one per token (%d): %#v", len(got), len(tokens), got)
	}
	// "We" (2 of 5 chars) then "'ve" (3 of 5) split 0-500 proportionally.
	if got[0].StartMillis != 0 || got[0].EndMillis != 200 || got[1].StartMillis != 200 || got[1].EndMillis != 500 {
		t.Fatalf("We/'ve timings = %#v %#v", got[0], got[1])
	}
	if got[2].TokenID != tokens[2].ID || got[2].StartMillis != 500 || got[2].EndMillis != 900 {
		t.Fatalf("known timing = %#v", got[2])
	}
	if got[3].StartMillis != 1000 || got[4].EndMillis != 1500 || got[3].EndMillis != got[4].StartMillis {
		t.Fatalf("gon/na timings = %#v %#v", got[3], got[4])
	}
	if got[5].StartMillis != 1500 || got[6].EndMillis != 2000 {
		t.Fatalf("do/n't timings = %#v %#v", got[5], got[6])
	}
}

func testUUID(last byte) pgtype.UUID {
	var bytes [16]byte
	bytes[15] = last
	return pgtype.UUID{Bytes: bytes, Valid: true}
}

// Real stretch from a Portuguese-Spanish interview: the ASR returned seven
// confident words with 20ms placeholder spans, then "lo" 1.8s later.
func collapsedFixture() []*db.AudioTranscriptWord {
	return []*db.AudioTranscriptWord{
		{Surface: "se", StartMillis: 124110, EndMillis: 124290},
		{Surface: "están", StartMillis: 124290, EndMillis: 124310},
		{Surface: "mudando", StartMillis: 124310, EndMillis: 124330},
		{Surface: "a", StartMillis: 124330, EndMillis: 124350},
		{Surface: "Portugal,", StartMillis: 124350, EndMillis: 124370},
		{Surface: "un", StartMillis: 124370, EndMillis: 124390},
		{Surface: "poco", StartMillis: 124390, EndMillis: 124410},
		{Surface: "parecido", StartMillis: 124410, EndMillis: 124430},
		{Surface: "lo", StartMillis: 126258, EndMillis: 126338},
	}
}

func TestRepairCollapsedWordsSpreadsRunAcrossTheHole(t *testing.T) {
	words := collapsedFixture()
	got := repairCollapsedWords(words)

	if words[1].EndMillis != 124310 {
		t.Fatal("input was modified")
	}
	if got[0] != words[0] || got[8] != words[8] {
		t.Fatal("words outside the run must be untouched")
	}
	// The run fills [124290, 126258] with no gaps or overlaps, in order.
	prev := int32(124290)
	for _, w := range got[1:8] {
		if w.StartMillis != prev || w.EndMillis <= w.StartMillis {
			t.Fatalf("%q = [%d,%d], want to start at %d", w.Surface, w.StartMillis, w.EndMillis, prev)
		}
		prev = w.EndMillis
	}
	if prev != 126258 {
		t.Fatalf("run ends at %d, want 126258", prev)
	}
	// "un" is now spoken ~1.2s after "están", not 80ms after it.
	if un := got[5]; un.StartMillis < 125400 || un.StartMillis > 125600 {
		t.Fatalf("un starts at %d, want ~125490", un.StartMillis)
	}
	// Weighted by letters: "a" gets far less time than "parecido".
	if a, parecido := got[3], got[7]; a.EndMillis-a.StartMillis >= parecido.EndMillis-parecido.StartMillis {
		t.Fatal("expected letter-weighted durations")
	}
}

func TestRepairCollapsedWordsLeavesUnbelievableRunsAlone(t *testing.T) {
	short := collapsedFixture()
	short[8].StartMillis, short[8].EndMillis = 124600, 124680 // 310ms for 7 words
	if got := repairCollapsedWords(short); got[5].StartMillis != 124370 {
		t.Fatalf("window too small to trust, but un moved to %d", got[5].StartMillis)
	}
	long := collapsedFixture()
	long[8].StartMillis, long[8].EndMillis = 135000, 135080 // >10s hole
	if got := repairCollapsedWords(long); got[5].StartMillis != 124370 {
		t.Fatalf("window too large to trust, but un moved to %d", got[5].StartMillis)
	}
	if got := repairCollapsedWords(collapsedFixture()[:8]); got[5].StartMillis != 124370 {
		t.Fatal("a run at the end of the track has no next word and must be left alone")
	}
	if got := repairCollapsedWords(collapsedFixture()[1:3]); got[0].StartMillis != 124290 {
		t.Fatal("runs shorter than the minimum must be left alone")
	}
}

func TestAlignTranscriptWordsUsesRepairedTimings(t *testing.T) {
	tokens := []*db.TextToken{
		{ID: testUUID(1), Surface: "se"}, {ID: testUUID(2), Surface: "están"}, {ID: testUUID(3), Surface: "mudando"},
		{ID: testUUID(4), Surface: "a"}, {ID: testUUID(5), Surface: "Portugal"}, {ID: testUUID(6), Surface: ","},
		{ID: testUUID(7), Surface: "un"}, {ID: testUUID(8), Surface: "poco"}, {ID: testUUID(9), Surface: "parecido"},
		{ID: testUUID(10), Surface: "lo"},
	}
	got := alignTranscriptWords(tokens, collapsedFixture())
	if len(got) != 9 || got[7].TokenID != tokens[8].ID || got[5].StartMillis < 125400 {
		t.Fatalf("un should start ~125.5s, got %#v", got)
	}
}
