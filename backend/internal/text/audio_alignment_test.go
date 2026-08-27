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

func testUUID(last byte) pgtype.UUID {
	var bytes [16]byte
	bytes[15] = last
	return pgtype.UUID{Bytes: bytes, Valid: true}
}
