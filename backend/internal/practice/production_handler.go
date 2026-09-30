package practice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
	"strings"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sukhmai/language-tutor/internal/analytics"
	"github.com/sukhmai/language-tutor/internal/db"
	"github.com/sukhmai/language-tutor/internal/jobs"
	"github.com/sukhmai/language-tutor/internal/mastery"
	"github.com/sukhmai/language-tutor/internal/review"
	"github.com/sukhmai/language-tutor/internal/text"
)

type Handlers struct {
	pool           *pgxpool.Pool
	queries        *db.Queries
	analyzer       text.AnalyzerClient
	grader         ProductionGrader
	analytics      *analytics.Client
	questionClient anthropic.Client
	questionModel  anthropic.Model
}

func NewHandlers(pool *pgxpool.Pool, analyzer text.AnalyzerClient, grader ProductionGrader, analyticsClient *analytics.Client, apiKey, model string) *Handlers {
	return &Handlers{pool: pool, queries: db.New(pool), analyzer: analyzer, grader: grader, analytics: analyticsClient, questionClient: anthropic.NewClient(option.WithAPIKey(apiKey), option.WithMaxRetries(2)), questionModel: anthropic.Model(model)}
}

func (h *Handlers) HandleGradeProduction(ctx context.Context, task *asynq.Task) error {
	var payload jobs.ProductionAttemptPayload
	if err := json.Unmarshal(task.Payload(), &payload); err != nil {
		return fmt.Errorf("production: unmarshal payload: %w", err)
	}
	var attemptID pgtype.UUID
	if err := attemptID.Scan(payload.AttemptID); err != nil {
		return fmt.Errorf("production: parse attempt id: %w", err)
	}
	attempt, err := h.queries.ClaimProductionAttempt(ctx, attemptID)
	if errors.Is(err, pgx.ErrNoRows) {
		// Already graded/skipped, or removed while queued. Every case is terminal.
		return nil
	}
	if err != nil {
		return fmt.Errorf("production: claim attempt: %w", err)
	}

	analysis, err := h.analyzer.Analyze(ctx, attempt.Answer, attempt.Language)
	if err != nil {
		return h.retryOrFail(ctx, attempt, fmt.Errorf("production: analyze learner sentence: %w", err))
	}
	lemmas := make([]string, 0, len(analysis.Tokens))
	foundTarget := false
	for _, token := range analysis.Tokens {
		lemma := strings.ToLower(strings.TrimSpace(token.Lemma))
		if lemma == "" {
			continue
		}
		lemmas = append(lemmas, lemma)
		if strings.EqualFold(lemma, attempt.TargetLemma) {
			foundTarget = true
		}
	}

	grade, err := h.grader.Grade(ctx, GradeInput{
		Language: attempt.Language, FeedbackLanguage: attempt.FeedbackLanguage,
		TargetLemma: attempt.TargetLemma, TargetTranslation: attempt.TargetTranslation,
		SourceSentence: attempt.SourceSentence, Answer: attempt.Answer,
		AnalyzerFoundLemma: foundTarget, AnalyzerLemmas: lemmas,
	})
	if err != nil {
		return h.retryOrFail(ctx, attempt, err)
	}
	outcome, points := productionScores(grade)
	evidence, err := json.Marshal(map[string]any{
		"prompt_version":       productionPromptVersion,
		"target_use":           grade.TargetUse,
		"task_fulfilled":       grade.TaskFulfilled,
		"detail_success":       grade.DetailSuccess,
		"ambition_success":     grade.AmbitionSuccess,
		"grader_evidence":      grade.Evidence,
		"analyzer_found_lemma": foundTarget,
		"analyzer_lemmas":      lemmas,
	})
	if err != nil {
		return h.retryOrFail(ctx, attempt, fmt.Errorf("production: marshal evidence: %w", err))
	}

	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return h.retryOrFail(ctx, attempt, fmt.Errorf("production: begin transaction: %w", err))
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	qtx := h.queries.WithTx(tx)

	priorRows, err := qtx.GetWordMasteryForWord(ctx, attempt.UserWordID)
	if err != nil {
		return h.retryOrFail(ctx, attempt, fmt.Errorf("production: load mastery: %w", err))
	}
	priorComposite := mastery.Composite(toSkillStates(priorRows))
	masteryRow, err := qtx.GetWordMastery(ctx, db.GetWordMasteryParams{
		UserWordID: attempt.UserWordID, Skill: mastery.SkillProduction, TargetForm: "",
	})
	if errors.Is(err, pgx.ErrNoRows) {
		masteryRow, err = qtx.UpsertWordMasteryBase(ctx, db.UpsertWordMasteryBaseParams{
			UserWordID: attempt.UserWordID, Skill: mastery.SkillProduction, TargetForm: "",
		})
	}
	if err != nil {
		return h.retryOrFail(ctx, attempt, fmt.Errorf("production: upsert mastery: %w", err))
	}
	if priorComposite > 0 && masteryRow.ProvisionalStrength == 0 &&
		masteryRow.VerifiedPositiveWeight == 0 && masteryRow.VerifiedNegativeWeight == 0 {
		if err := qtx.SeedSkillPriorFromComposite(ctx, db.SeedSkillPriorFromCompositeParams{
			UserWordID: attempt.UserWordID, Skill: mastery.SkillProduction, TargetForm: "",
			ProvisionalProbability: priorComposite,
			ProvisionalStrength:    mastery.NewSkillPriorStrength, ModelVersion: mastery.ModelVersion,
		}); err != nil {
			return h.retryOrFail(ctx, attempt, fmt.Errorf("production: seed mastery: %w", err))
		}
		masteryRow.ProvisionalProbability = priorComposite
		masteryRow.ProvisionalStrength = mastery.NewSkillPriorStrength
	}
	state := mastery.ApplyEvidence(mastery.State{
		ProvisionalProbability: masteryRow.ProvisionalProbability,
		ProvisionalStrength:    masteryRow.ProvisionalStrength,
		VerifiedPositive:       masteryRow.VerifiedPositiveWeight,
		VerifiedNegative:       masteryRow.VerifiedNegativeWeight,
	}, outcome, 1)
	if _, err := qtx.UpdateWordMastery(ctx, db.UpdateWordMasteryParams{
		UserWordID: attempt.UserWordID, Skill: mastery.SkillProduction, TargetForm: "",
		VerifiedPositiveWeight: state.VerifiedPositive,
		VerifiedNegativeWeight: state.VerifiedNegative,
		MasteryProbability:     mastery.SkillScore(state, priorComposite),
		LastEvidenceAt:         pgtype.Timestamptz{Time: attempt.SubmittedAt.Time, Valid: true},
		ModelVersion:           mastery.ModelVersion,
	}); err != nil {
		return h.retryOrFail(ctx, attempt, fmt.Errorf("production: update mastery: %w", err))
	}
	masteryRows, err := qtx.GetWordMasteryForWord(ctx, attempt.UserWordID)
	if err != nil {
		return h.retryOrFail(ctx, attempt, fmt.Errorf("production: reload mastery: %w", err))
	}
	masteryScore := mastery.Composite(toSkillStates(masteryRows))
	if _, err := qtx.InsertEvidenceEvent(ctx, db.InsertEvidenceEventParams{
		UserWordID: attempt.UserWordID, Skill: mastery.SkillProduction,
		Source: "free_composition", TargetForm: "", Outcome: outcome, Weight: 1,
		SourceID: attempt.ID, Metadata: evidence,
		MasteryAfter: pgtype.Float8{Float64: masteryScore, Valid: true},
	}); err != nil {
		return h.retryOrFail(ctx, attempt, fmt.Errorf("production: insert evidence: %w", err))
	}
	if _, err := qtx.UpdateUserWordMasteryCache(ctx, db.UpdateUserWordMasteryCacheParams{
		ID: attempt.UserWordID, UserID: attempt.UserID, MasteryScore: masteryScore,
		Status: review.StatusFor(masteryScore, false),
	}); err != nil {
		return h.retryOrFail(ctx, attempt, fmt.Errorf("production: update word mastery: %w", err))
	}
	if _, err := qtx.CompleteProductionAttempt(ctx, db.CompleteProductionAttemptParams{
		ID:               attempt.ID,
		TargetUseOutcome: pgtype.Float8{Float64: outcome, Valid: true},
		TaskFulfilled:    pgtype.Bool{Bool: grade.TaskFulfilled, Valid: true},
		DetailBonus:      grade.DetailSuccess && points > 0,
		AmbitionBonus:    grade.AmbitionSuccess && points > 0,
		TotalPoints:      pgtype.Int2{Int16: int16(points), Valid: true},
		Feedback:         grade.Feedback, Correction: grade.Correction,
		Evidence: evidence, Model: grade.Model,
	}); err != nil {
		return h.retryOrFail(ctx, attempt, fmt.Errorf("production: complete attempt: %w", err))
	}
	if err := tx.Commit(ctx); err != nil {
		return h.retryOrFail(ctx, attempt, fmt.Errorf("production: commit: %w", err))
	}
	h.analytics.CaptureOnce(attempt.UserID.String(), "production attempt graded", attempt.ID.String(), map[string]any{
		"production_attempt_id": attempt.ID.String(), "practice_session_id": attempt.SessionID.String(),
		"language": attempt.Language, "target_language": attempt.TargetLanguage,
		"target_use_outcome": outcome,
		"task_fulfilled":     grade.TaskFulfilled, "total_points": points,
		"detail_bonus":   grade.DetailSuccess && points > 0,
		"ambition_bonus": grade.AmbitionSuccess && points > 0,
		"mastery_before": priorComposite, "mastery_after": masteryScore,
	})
	return nil
}

func productionScores(grade ProductionGrade) (float64, int) {
	var outcome float64
	var points int
	switch grade.TargetUse {
	case "correct":
		if grade.TaskFulfilled {
			outcome, points = 1, 3
		}
	case "partial":
		if grade.TaskFulfilled {
			outcome, points = 0.5, 2
		}
	}
	if points > 0 && grade.DetailSuccess {
		points++
	}
	if points > 0 && grade.AmbitionSuccess {
		points++
	}
	if points > 5 {
		points = 5
	}
	return outcome, points
}

func (h *Handlers) retryOrFail(ctx context.Context, attempt *db.ProductionAttempt, cause error) error {
	retryCount, _ := asynq.GetRetryCount(ctx)
	maxRetry, _ := asynq.GetMaxRetry(ctx)
	if retryCount >= maxRetry {
		_ = h.queries.FailProductionAttempt(ctx, db.FailProductionAttemptParams{
			ID: attempt.ID, FailureMessage: pgtype.Text{String: cause.Error(), Valid: true},
		})
		h.analytics.CaptureOnce(attempt.UserID.String(), "production attempt failed", attempt.ID.String(), map[string]any{
			"production_attempt_id": attempt.ID.String(),
			"practice_session_id":   attempt.SessionID.String(),
			"language":              attempt.Language,
			"target_language":       attempt.TargetLanguage,
			"retry_count":           retryCount,
		})
	}
	return cause
}

func toSkillStates(rows []*db.WordMastery) []mastery.SkillState {
	states := make([]mastery.SkillState, len(rows))
	for i, row := range rows {
		states[i] = mastery.SkillState{Skill: row.Skill, State: mastery.State{
			ProvisionalProbability: row.ProvisionalProbability,
			ProvisionalStrength:    row.ProvisionalStrength,
			VerifiedPositive:       row.VerifiedPositiveWeight,
			VerifiedNegative:       row.VerifiedNegativeWeight,
		}}
	}
	return states
}
