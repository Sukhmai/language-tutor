package api

import (
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/db"
	vocabv1 "github.com/sukhmai/language-tutor/internal/gen/vocab/v1"
	"github.com/sukhmai/language-tutor/internal/mastery"
)

func testUUID(value byte) pgtype.UUID {
	var bytes [16]byte
	bytes[15] = value
	return pgtype.UUID{Bytes: bytes, Valid: true}
}

func TestComposePracticeSessionBuildsWarmupFocusTransferArc(t *testing.T) {
	anchor := testUUID(90)
	other := []pgtype.UUID{testUUID(91), testUUID(92), testUUID(93)}
	cards := make([]*vocabv1.ReviewCard, 6)
	rows := make(map[string]*db.ReviewCard, len(cards))
	contexts := make(map[pgtype.UUID]*db.WordContext, len(cards))
	for i := range cards {
		id := fmt.Sprintf("card-%d", i)
		wordID := testUUID(byte(i + 1))
		status := "learning"
		if i == 0 {
			status = "strong"
		}
		cards[i] = &vocabv1.ReviewCard{Id: id, Word: &vocabv1.UserWord{Status: status}}
		rows[id] = &db.ReviewCard{ID: testUUID(byte(i + 20)), UserWordID: wordID, Phase: "active"}
		source := anchor
		if i < 2 {
			source = other[i]
		} else if i == 5 {
			source = other[2]
		}
		contexts[wordID] = &db.WordContext{TextID: source}
	}

	plan := composePracticeSession(cards, rows, contexts, 6)
	if plan.anchorTextID != anchor {
		t.Fatalf("anchor = %v, want %v", plan.anchorTextID, anchor)
	}
	wantSections := []string{"warmup", "warmup", "focus", "focus", "focus", "transfer"}
	for i, want := range wantSections {
		if got := plan.cards[i].Section; got != want {
			t.Errorf("card %d section = %q, want %q", i, got, want)
		}
	}
}

func TestComposePracticeSessionDoesNotUseNewCardsAsWarmup(t *testing.T) {
	cards := []*vocabv1.ReviewCard{
		{Id: "new", Word: &vocabv1.UserWord{Status: "known"}},
		{Id: "due", Word: &vocabv1.UserWord{Status: "learning"}},
	}
	rows := map[string]*db.ReviewCard{
		"new": {Phase: "new"},
		"due": {Phase: "active"},
	}

	plan := composePracticeSession(cards, rows, nil, 2)
	if got := plan.cards[0].Id; got != "due" {
		t.Fatalf("first card = %q, want due", got)
	}
	if got := plan.cards[0].Section; got != "warmup" {
		t.Fatalf("due card section = %q, want warmup", got)
	}
	if got := plan.cards[1].Section; got != "transfer" {
		t.Fatalf("new card section = %q, want transfer", got)
	}
}

func TestAddProductionChallengeUsesEncounteredContentWordBeforeTransfer(t *testing.T) {
	wordID := testUUID(1)
	cardID := testUUID(2)
	cards := []*vocabv1.ReviewCard{
		{Id: "focus-card", Section: "focus", Word: &vocabv1.UserWord{
			Id: wordID.String(), Lemma: "aprovechar", Pos: "VERB", Translation: "to make use of",
		}},
		{Id: "transfer-card", Section: "transfer", Word: &vocabv1.UserWord{Id: testUUID(3).String()}},
	}
	rows := map[string]*db.ReviewCard{
		"focus-card":    {ID: cardID, UserWordID: wordID, Phase: "active"},
		"transfer-card": {ID: testUUID(4), UserWordID: testUUID(3), Phase: "active"},
	}
	contexts := map[pgtype.UUID]*db.WordContext{
		wordID: {Snippet: "Hay que aprovechar el tiempo."},
	}

	plan := addProductionChallenge(practicePlan{cards: cards}, rows, contexts)
	if len(plan.cards) != 3 {
		t.Fatalf("card count = %d, want 3", len(plan.cards))
	}
	production := plan.cards[1]
	if production.Mode != vocabv1.ReviewMode_REVIEW_MODE_PRODUCTION || production.Section != "production" {
		t.Fatalf("middle card = mode %v section %q, want production", production.Mode, production.Section)
	}
	if production.Word.GetId() != wordID.String() || production.PromptTranslation != "to make use of" {
		t.Fatalf("production target = %#v, want selected focus word", production)
	}
	if plan.productionSourceSentence != "Hay que aprovechar el tiempo." {
		t.Fatalf("source sentence = %q", plan.productionSourceSentence)
	}
}

func TestReviewModeForSkillKeepsLegacyTypedEvidenceDistinct(t *testing.T) {
	if got := reviewModeForSkill(mastery.SkillLegacyTypedRecognition); got != vocabv1.ReviewMode_REVIEW_MODE_TYPED_RECOGNITION {
		t.Fatalf("legacy mode = %v, want typed recognition", got)
	}
	if got := reviewModeForSkill(mastery.SkillProduction); got != vocabv1.ReviewMode_REVIEW_MODE_PRODUCTION {
		t.Fatalf("free-composition mode = %v, want production", got)
	}
	if got := reviewModeForSkill("future_listening_exercise"); got != vocabv1.ReviewMode_REVIEW_MODE_UNSPECIFIED {
		t.Fatalf("future mode = %v, want unspecified", got)
	}
}
