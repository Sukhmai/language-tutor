package api

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/db"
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
