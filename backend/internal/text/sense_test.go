package text

import (
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/db"
)

func TestSenseIDForRankSelectsTheContextualDictionarySense(t *testing.T) {
	first := pgtype.UUID{Bytes: [16]byte{1}, Valid: true}
	second := pgtype.UUID{Bytes: [16]byte{2}, Valid: true}
	idx := senseIndex{
		{lemma: "correr", pos: "VERB"}: {ids: []pgtype.UUID{first, second}},
	}
	token := &db.TextToken{Lemma: "correr", Pos: "VERB"}

	if got := senseIDForRank(idx, token, 2); got != second {
		t.Fatalf("senseIDForRank(rank=2) = %v, want second dictionary sense", got)
	}
	if got := senseIDForRank(idx, token, 0); got.Valid {
		t.Fatalf("senseIDForRank(rank=0) = %v, want unresolved UUID", got)
	}
}

func TestSenseGroupNeedsLLMForDictionaryGap(t *testing.T) {
	if !(senseGroup{}).needsLLM() {
		t.Fatal("an empty sense group should require LLM enrichment")
	}
}

func TestSenseGroupWithOneSenseUsesTheDictionaryFallback(t *testing.T) {
	group := senseGroup{senses: []string{"to run"}, ids: []pgtype.UUID{{Valid: true}}}
	if group.needsLLM() {
		t.Fatal("a single canonical sense should not require LLM enrichment")
	}
}
