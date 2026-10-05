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
