package api

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/db"
	vocabv1 "github.com/sukhmai/language-tutor/internal/gen/vocab/v1"
)

func TestEvidenceEventToProtoPreservesForwardCompatibleIdentity(t *testing.T) {
	at := time.Date(2026, time.September, 10, 12, 30, 0, 0, time.UTC)
	got := evidenceEventToProto(&db.EvidenceEvent{
		Skill: "future_listening_exercise", Source: "listening_challenge", Outcome: 0.5,
		MasteryAfter: pgtype.Float8{Float64: 0.72, Valid: true},
		CreatedAt:    pgtype.Timestamptz{Time: at, Valid: true},
	})

	if got.Skill != "future_listening_exercise" || got.Source != "listening_challenge" || got.Outcome != 0.5 {
		t.Fatalf("event identity = %#v", got)
	}
	if got.Mode != vocabv1.ReviewMode_REVIEW_MODE_UNSPECIFIED {
		t.Fatalf("mode = %v, want unspecified", got.Mode)
	}
	if got.Correct || !got.HasMasteryAfter || got.MasteryAfter != 0.72 {
		t.Fatalf("event scoring = %#v", got)
	}
}
