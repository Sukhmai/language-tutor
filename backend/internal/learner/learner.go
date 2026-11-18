// Package learner is the single write path for learner state. Any product
// that observes the learner answering something about a word records it with
// Record; nothing else writes word_mastery's verified counts, evidence_events
// or the user_words mastery cache.
//
// Learner state is an event log plus projections: evidence_events is the
// source of truth, and word_mastery / user_words.mastery_score are derived
// from it (db/seed/recompute_mastery rebuilds them by replaying the log). See
// docs/learner-state-platform.md for the product contract.
package learner

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/db"
	"github.com/sukhmai/language-tutor/internal/mastery"
	"github.com/sukhmai/language-tutor/internal/review"
)

// Store is the subset of *db.Queries Record needs. Callers pass a Queries
// bound to their own transaction so the evidence commits (or rolls back)
// together with the product's own rows.
type Store interface {
	GetWordMasteryForWord(ctx context.Context, userWordID pgtype.UUID) ([]*db.WordMastery, error)
	GetWordMastery(ctx context.Context, arg db.GetWordMasteryParams) (*db.WordMastery, error)
	UpsertWordMasteryBase(ctx context.Context, arg db.UpsertWordMasteryBaseParams) (*db.WordMastery, error)
	SeedSkillPriorFromComposite(ctx context.Context, arg db.SeedSkillPriorFromCompositeParams) error
	UpdateWordMastery(ctx context.Context, arg db.UpdateWordMasteryParams) (*db.WordMastery, error)
	InsertEvidenceEvent(ctx context.Context, arg db.InsertEvidenceEventParams) (*db.EvidenceEvent, error)
	UpdateUserWordMasteryCache(ctx context.Context, arg db.UpdateUserWordMasteryCacheParams) (*db.UserWord, error)
}

var _ Store = (*db.Queries)(nil)

// Evidence is one observation of the learner on one word and skill.
type Evidence struct {
	UserID     pgtype.UUID
	UserWordID pgtype.UUID
	Skill      string // a mastery.Skill* constant
	Source     string // a mastery.Source* constant naming the product
	TargetForm string
	Outcome    float64 // 0..1
	// Weight is the evidence strength actually applied and stored; replay
	// (recompute_mastery) uses the stored value, so it must be final here.
	Weight          float64
	ReviewCardID    pgtype.UUID
	SourceID        pgtype.UUID // the product's own row (attempt, card, ...)
	LatencyMs       pgtype.Int4
	Metadata        []byte // JSON object; nil means {}. Put the exercise kind in "kind".
	SubmittedAnswer string
	At              time.Time // when the learner answered; zero means now
}

// Result is the learner's state for the word after the evidence.
type Result struct {
	CompositeBefore float64 // the word's composite before this evidence
	SkillScore      float64 // the evidenced skill's posterior
	Composite       float64 // the word's composite mastery
	Status          string  // review.StatusFor(Composite)
}

// ErrInvalidEvidence wraps validation failures; they are caller bugs.
var ErrInvalidEvidence = errors.New("learner: invalid evidence")

func (ev Evidence) validate() error {
	switch {
	case !ev.UserID.Valid || !ev.UserWordID.Valid:
		return fmt.Errorf("%w: missing user or word id", ErrInvalidEvidence)
	case ev.Source == "":
		return fmt.Errorf("%w: empty source", ErrInvalidEvidence)
	case !mastery.KnownSkill(ev.Skill):
		return fmt.Errorf("%w: unknown skill %q", ErrInvalidEvidence, ev.Skill)
	case !(ev.Outcome >= 0 && ev.Outcome <= 1):
		return fmt.Errorf("%w: outcome %v outside [0,1]", ErrInvalidEvidence, ev.Outcome)
	case !(ev.Weight > 0):
		return fmt.Errorf("%w: weight %v must be > 0", ErrInvalidEvidence, ev.Weight)
	}
	return nil
}

// Record folds one piece of evidence into the learner's state for a word:
//
//  1. a skill evidenced for the first time inherits the word's current
//     composite as its prior, so introducing the skill does not move the
//     number -- only the answer does;
//  2. the answer is applied to the skill's verified counts;
//  3. the event is appended to evidence_events with the resulting composite;
//  4. the user_words mastery cache is refreshed.
//
// The word must already be a user_words row (see vocab.EnsureSavedLexeme).
func Record(ctx context.Context, q Store, ev Evidence) (Result, error) {
	if err := ev.validate(); err != nil {
		return Result{}, err
	}
	at := ev.At
	if at.IsZero() {
		at = time.Now()
	}
	metadata := ev.Metadata
	if metadata == nil {
		metadata = []byte("{}")
	}

	priorRows, err := q.GetWordMasteryForWord(ctx, ev.UserWordID)
	if err != nil {
		return Result{}, fmt.Errorf("learner: load mastery: %w", err)
	}
	priorComposite := mastery.Composite(SkillStates(priorRows))

	key := db.GetWordMasteryParams{UserWordID: ev.UserWordID, Skill: ev.Skill, TargetForm: ev.TargetForm}
	row, err := q.GetWordMastery(ctx, key)
	if errors.Is(err, pgx.ErrNoRows) {
		row, err = q.UpsertWordMasteryBase(ctx, db.UpsertWordMasteryBaseParams{
			UserWordID: ev.UserWordID, Skill: ev.Skill, TargetForm: ev.TargetForm,
		})
	}
	if err != nil {
		return Result{}, fmt.Errorf("learner: upsert mastery: %w", err)
	}

	if priorComposite > 0 && row.ProvisionalStrength == 0 &&
		row.VerifiedPositiveWeight == 0 && row.VerifiedNegativeWeight == 0 {
		if err := q.SeedSkillPriorFromComposite(ctx, db.SeedSkillPriorFromCompositeParams{
			UserWordID: ev.UserWordID, Skill: ev.Skill, TargetForm: ev.TargetForm,
			ProvisionalProbability: priorComposite,
			ProvisionalStrength:    mastery.NewSkillPriorStrength,
			ModelVersion:           mastery.ModelVersion,
		}); err != nil {
			return Result{}, fmt.Errorf("learner: seed prior: %w", err)
		}
		row.ProvisionalProbability = priorComposite
		row.ProvisionalStrength = mastery.NewSkillPriorStrength
	}

	state := mastery.ApplyEvidence(stateOf(row), ev.Outcome, ev.Weight)
	skillScore := mastery.SkillScore(state, priorComposite)
	if _, err := q.UpdateWordMastery(ctx, db.UpdateWordMasteryParams{
		UserWordID: ev.UserWordID, Skill: ev.Skill, TargetForm: ev.TargetForm,
		VerifiedPositiveWeight: state.VerifiedPositive,
		VerifiedNegativeWeight: state.VerifiedNegative,
		MasteryProbability:     skillScore,
		LastEvidenceAt:         pgtype.Timestamptz{Time: at, Valid: true},
		ModelVersion:           mastery.ModelVersion,
	}); err != nil {
		return Result{}, fmt.Errorf("learner: update mastery: %w", err)
	}

	rows, err := q.GetWordMasteryForWord(ctx, ev.UserWordID)
	if err != nil {
		return Result{}, fmt.Errorf("learner: reload mastery: %w", err)
	}
	composite := mastery.Composite(SkillStates(rows))
	status := review.StatusFor(composite, false)

	if _, err := q.InsertEvidenceEvent(ctx, db.InsertEvidenceEventParams{
		UserWordID: ev.UserWordID, ReviewCardID: ev.ReviewCardID,
		Skill: ev.Skill, Source: ev.Source, TargetForm: ev.TargetForm,
		Outcome: ev.Outcome, Weight: ev.Weight, LatencyMs: ev.LatencyMs,
		SourceID: ev.SourceID, Metadata: metadata,
		SubmittedAnswer: ev.SubmittedAnswer,
		MasteryAfter:    pgtype.Float8{Float64: composite, Valid: true},
	}); err != nil {
		return Result{}, fmt.Errorf("learner: insert evidence: %w", err)
	}
	if _, err := q.UpdateUserWordMasteryCache(ctx, db.UpdateUserWordMasteryCacheParams{
		ID: ev.UserWordID, UserID: ev.UserID, MasteryScore: composite, Status: status,
	}); err != nil {
		return Result{}, fmt.Errorf("learner: update word cache: %w", err)
	}
	return Result{CompositeBefore: priorComposite, SkillScore: skillScore, Composite: composite, Status: status}, nil
}

// SkillStates adapts persisted word_mastery rows to the composite's input.
func SkillStates(rows []*db.WordMastery) []mastery.SkillState {
	states := make([]mastery.SkillState, len(rows))
	for i, row := range rows {
		states[i] = mastery.SkillState{Skill: row.Skill, State: stateOf(row)}
	}
	return states
}

func stateOf(row *db.WordMastery) mastery.State {
	return mastery.State{
		ProvisionalProbability: row.ProvisionalProbability,
		ProvisionalStrength:    row.ProvisionalStrength,
		VerifiedPositive:       row.VerifiedPositiveWeight,
		VerifiedNegative:       row.VerifiedNegativeWeight,
	}
}
