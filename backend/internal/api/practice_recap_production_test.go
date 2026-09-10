package api

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/db"
	vocabv1 "github.com/sukhmai/language-tutor/internal/gen/vocab/v1"
)

type recapProductionQuerier struct {
	attempt       *db.ProductionAttempt
	allowedUserID pgtype.UUID
	got           db.GetProductionAttemptBySessionParams
}

func (q *recapProductionQuerier) GetProductionAttemptBySession(_ context.Context, arg db.GetProductionAttemptBySessionParams) (*db.ProductionAttempt, error) {
	q.got = arg
	if arg.UserID != q.allowedUserID || q.attempt == nil {
		return nil, pgx.ErrNoRows
	}
	return q.attempt, nil
}

func TestProductionAttemptForRecapStates(t *testing.T) {
	sessionID := testUUID(1)
	userID := testUUID(2)

	for _, status := range []string{"queued", "graded", "failed", "skipped"} {
		t.Run(status, func(t *testing.T) {
			q := &recapProductionQuerier{
				allowedUserID: userID,
				attempt: &db.ProductionAttempt{
					ID: testUUID(3), Status: status, Answer: "Escribí mi frase.", Feedback: "Useful feedback",
					Correction: "Una corrección.", DetailBonus: true, AmbitionBonus: true,
					TaskFulfilled: pgtype.Bool{Bool: true, Valid: true},
					TotalPoints:   pgtype.Int2{Int16: 5, Valid: true},
				},
			}
			got, err := productionAttemptForRecap(context.Background(), q, sessionID, userID)
			if err != nil {
				t.Fatal(err)
			}
			if got == nil || got.Status != status {
				t.Fatalf("got %#v, want status %q", got, status)
			}
			if got.Answer != "Escribí mi frase." {
				t.Fatalf("answer = %q, want learner's submitted sentence", got.Answer)
			}
			if q.got.SessionID != sessionID || q.got.UserID != userID {
				t.Fatalf("query scope = %#v, want session and user scope", q.got)
			}
		})
	}
}

func TestProductionAttemptForRecapAbsentAndOwnershipIsolation(t *testing.T) {
	sessionID := testUUID(1)
	ownerID := testUUID(2)
	otherUserID := testUUID(4)
	q := &recapProductionQuerier{
		allowedUserID: ownerID,
		attempt:       &db.ProductionAttempt{ID: testUUID(3), Status: "graded"},
	}

	got, err := productionAttemptForRecap(context.Background(), q, sessionID, otherUserID)
	if err != nil {
		t.Fatal(err)
	}
	if got != nil {
		t.Fatalf("other user's attempt leaked into recap: %#v", got)
	}

	q.attempt = nil
	got, err = productionAttemptForRecap(context.Background(), q, sessionID, ownerID)
	if err != nil || got != nil {
		t.Fatalf("recap without production = (%#v, %v), want (nil, nil)", got, err)
	}
}

func TestReviewItemPrompt(t *testing.T) {
	cases := []struct {
		name                  string
		card                  *vocabv1.ReviewCard
		wantBefore, wantAfter string
		wantOptions           []string
	}{
		{
			name: "recall splits the sentence around the blank",
			card: &vocabv1.ReviewCard{
				Mode:          vocabv1.ReviewMode_REVIEW_MODE_RECALL,
				SnippetBefore: "No lo he visto ",
				SnippetAfter:  " en mi vida.",
			},
			wantBefore: "No lo he visto ", wantAfter: " en mi vida.",
		},
		{
			name: "recognition shows the lemma and carries the options",
			card: &vocabv1.ReviewCard{
				Mode:              vocabv1.ReviewMode_REVIEW_MODE_RECOGNITION,
				Word:              &vocabv1.UserWord{Lemma: "nunca"},
				PromptTranslation: "never",
				Options:           []string{"never", "always", "sometimes", "often"},
				SnippetBefore:     "ignored",
			},
			wantBefore:  "nunca",
			wantOptions: []string{"never", "always", "sometimes", "often"},
		},
		{
			name: "typed recognition carries the gloss without options",
			card: &vocabv1.ReviewCard{
				Mode:              vocabv1.ReviewMode_REVIEW_MODE_TYPED_RECOGNITION,
				PromptTranslation: "never",
				Options:           []string{"never", "always"},
			},
			wantBefore: "never",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before, after, options := reviewItemPrompt(tc.card)
			if before != tc.wantBefore || after != tc.wantAfter {
				t.Fatalf("prompt = (%q, %q), want (%q, %q)", before, after, tc.wantBefore, tc.wantAfter)
			}
			if len(options) != len(tc.wantOptions) {
				t.Fatalf("options = %v, want %v", options, tc.wantOptions)
			}
			for i := range options {
				if options[i] != tc.wantOptions[i] {
					t.Fatalf("options = %v, want %v", options, tc.wantOptions)
				}
			}
		})
	}
}

func TestReviewItemCorrectAnswer(t *testing.T) {
	cases := []struct {
		name         string
		card         *vocabv1.ReviewCard
		fromEvidence string
		lemma        string
		want         string
	}{
		{
			name:         "evidence target_form wins when set",
			card:         &vocabv1.ReviewCard{Mode: vocabv1.ReviewMode_REVIEW_MODE_RECALL},
			fromEvidence: "fueron",
			want:         "fueron",
		},
		{
			name: "recognition falls back to the canonical gloss",
			card: &vocabv1.ReviewCard{
				Mode:              vocabv1.ReviewMode_REVIEW_MODE_RECOGNITION,
				Word:              &vocabv1.UserWord{Lemma: "nunca"},
				PromptTranslation: "never",
			},
			want: "never",
		},
		{
			name: "typed recognition falls back to the payload lemma",
			card: &vocabv1.ReviewCard{
				Mode:              vocabv1.ReviewMode_REVIEW_MODE_TYPED_RECOGNITION,
				Word:              &vocabv1.UserWord{Lemma: "nunca"},
				PromptTranslation: "never",
			},
			want: "nunca",
		},
		{
			name:  "typed recognition uses the query lemma when the payload has none",
			card:  &vocabv1.ReviewCard{Mode: vocabv1.ReviewMode_REVIEW_MODE_TYPED_RECOGNITION},
			lemma: "nunca",
			want:  "nunca",
		},
		{
			name: "recall with no evidence stays empty",
			card: &vocabv1.ReviewCard{Mode: vocabv1.ReviewMode_REVIEW_MODE_RECALL},
			want: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := reviewItemCorrectAnswer(tc.card, tc.fromEvidence, tc.lemma); got != tc.want {
				t.Fatalf("reviewItemCorrectAnswer = %q, want %q", got, tc.want)
			}
		})
	}
}
