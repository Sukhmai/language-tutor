package text

import (
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/db"
)

func TestSenseIDForRankSelectsTheContextualDictionarySense(t *testing.T) {
	first := pgtype.UUID{Bytes: [16]byte{1}, Valid: true}
	second := pgtype.UUID{Bytes: [16]byte{2}, Valid: true}
	// senses and ids are always appended together by lookupSenses, so the
	// fixture carries both; offered() reads the pair.
	idx := senseIndex{
		{lemma: "correr", pos: "VERB"}: {
			senses: []string{"to run", "to flow"},
			ids:    []pgtype.UUID{first, second},
		},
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

func TestSenseGroupWithOneProvisionalSenseSkipsTheLLM(t *testing.T) {
	group := senseGroup{
		provisional:    []string{"streaming"},
		provisionalIDs: []pgtype.UUID{{Valid: true}},
	}
	if group.needsLLM() {
		t.Fatal("a lone provisional sense leaves the model nothing to choose between")
	}
}

func TestSenseGroupWithSeveralProvisionalSensesStillNeedsTheLLM(t *testing.T) {
	group := senseGroup{
		provisional:    []string{"streaming", "to stream"},
		provisionalIDs: []pgtype.UUID{{Valid: true}, {Valid: true}},
	}
	if !group.needsLLM() {
		t.Fatal("an ambiguous provisional group still needs contextual resolution")
	}
}

func TestSenseGroupOffersTheDictionaryBeforeProvisionalSenses(t *testing.T) {
	// Not a shape the seed data produces -- lexeme_senses is UNIQUE on
	// (lexeme_id, sense_rank), so the two sources never coexist for one
	// lexeme. Pinned anyway: if that ever changes, the curated list must win.
	group := senseGroup{
		senses:      []string{"hour", "time"},
		ids:         []pgtype.UUID{{Valid: true}, {Valid: true}},
		provisional: []string{"hour"},
	}
	offered, _ := group.offered()
	if len(offered) != 2 || offered[0] != "hour" || offered[1] != "time" {
		t.Fatalf("offered = %v, want the dictionary senses", offered)
	}
	if !group.needsLLM() {
		t.Fatal("an ambiguous dictionary group needs the LLM regardless of provisional senses")
	}
}

func TestSenseGroupOffersStoredProvisionalSensesInsteadOfRegenerating(t *testing.T) {
	// The whole point of option A: a lexeme the dictionary misses but an
	// earlier text already described is disambiguated by choosing among the
	// stored senses, never by generating them again.
	first := pgtype.UUID{Bytes: [16]byte{7}, Valid: true}
	second := pgtype.UUID{Bytes: [16]byte{8}, Valid: true}
	group := senseGroup{
		provisional:    []string{"wasteland", "vacant lot"},
		provisionalIDs: []pgtype.UUID{first, second},
	}
	offered, ids := group.offered()
	if len(offered) != 2 || offered[0] != "wasteland" {
		t.Fatalf("offered = %v, want the stored provisional senses", offered)
	}
	if ids[1] != second {
		t.Fatalf("offered ids = %v, want the provisional sense ids", ids)
	}
	if !group.needsLLM() {
		t.Fatal("two candidate senses still need contextual disambiguation")
	}

	// And the rank the model returns must resolve against those ids.
	idx := senseIndex{{lemma: "descampado", pos: "NOUN"}: group}
	tok := &db.TextToken{Lemma: "descampado", Pos: "NOUN"}
	if got := senseIDForRank(idx, tok, 2); got != second {
		t.Fatalf("senseIDForRank(rank=2) = %v, want the second provisional sense", got)
	}
}

func TestAlternatesForKeepsCuratedDictionaryAlternates(t *testing.T) {
	// The model is no longer asked for alternates, so a dictionary-backed
	// token must come out of the contextual pass with the list HandleAnalyze
	// wrote from sense_rank 2+ still intact.
	idx := senseIndex{
		{lemma: "banco", pos: "NOUN"}: {senses: []string{"bank", "bench", "pew"}},
	}
	tok := &db.TextToken{
		Lemma:           "banco",
		Pos:             "NOUN",
		AltTranslations: []string{"bench", "pew"},
	}
	// The occurrence resolved to rank 2 ("bench"), so the alternates are the
	// other curated senses -- not the analyze-time rank 2+ list, which would
	// repeat the chosen gloss.
	got := alternatesFor(tok, TokenTranslation{Primary: "bench", SenseRank: 2}, idx)
	if len(got) != 2 || got[0] != "bank" || got[1] != "pew" {
		t.Fatalf("alternatesFor = %v, want the curated senses minus the chosen one", got)
	}
}

func TestAlternatesForUsesGeneratedSensesForADictionaryGap(t *testing.T) {
	tok := &db.TextToken{Lemma: "descampado", Pos: "NOUN"}
	tr := TokenTranslation{
		Primary: "wasteland",
		ProvisionalSenses: []DictionarySense{
			{Rank: 1, Translation: "wasteland"},
			{Rank: 2, Translation: "uncultivated land"},
		},
		ProvisionalSenseRank: 1,
	}
	got := alternatesFor(tok, tr, senseIndex{})
	// The chosen sense is already the primary gloss; only the others are
	// alternates.
	if len(got) != 1 || got[0] != "uncultivated land" {
		t.Fatalf("alternatesFor = %v, want only the unchosen generated sense", got)
	}
}

func TestAlternatesForLeavesAGapTokenAloneWhenNothingWasGenerated(t *testing.T) {
	tok := &db.TextToken{Lemma: "xyzzy", Pos: "NOUN", AltTranslations: []string{"prior"}}
	got := alternatesFor(tok, TokenTranslation{Primary: "gloss"}, senseIndex{})
	if len(got) != 1 || got[0] != "prior" {
		t.Fatalf("alternatesFor = %v, want the existing alternates untouched", got)
	}
}

func TestAlternatesForKeepsTheAnalyzeTimeListWhenTheSenseIsUnresolved(t *testing.T) {
	idx := senseIndex{
		{lemma: "banco", pos: "NOUN"}: {senses: []string{"bank", "bench", "pew"}},
	}
	tok := &db.TextToken{Lemma: "banco", Pos: "NOUN", AltTranslations: []string{"bench", "pew"}}
	got := alternatesFor(tok, TokenTranslation{Primary: "bank", SenseRank: 0}, idx)
	if len(got) != 2 || got[0] != "bench" {
		t.Fatalf("alternatesFor = %v, want the untouched analyze-time alternates", got)
	}
}
