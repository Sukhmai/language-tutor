package comprehension

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sukhmai/language-tutor/internal/db"
	"github.com/sukhmai/language-tutor/internal/jobs"
)

type Handlers struct {
	pool    *pgxpool.Pool
	queries *db.Queries
	client  Client
	model   string
}

func NewHandlers(pool *pgxpool.Pool, client Client, model string) *Handlers {
	return &Handlers{pool: pool, queries: db.New(pool), client: client, model: model}
}

func (h *Handlers) HandleGenerate(ctx context.Context, task *asynq.Task) error {
	var payload jobs.ComprehensionPayload
	if err := json.Unmarshal(task.Payload(), &payload); err != nil {
		return fmt.Errorf("comprehension generate: decode payload: %w", err)
	}
	id, err := parseID(payload.SessionID)
	if err != nil {
		return err
	}
	session, err := h.queries.GetComprehensionSessionByID(ctx, id)
	if err != nil {
		return fmt.Errorf("comprehension generate: load session: %w", err)
	}
	if session.GenerationStatus == db.ComprehensionGenerationStatusReady {
		return nil
	}
	if err := h.queries.SetComprehensionGenerating(ctx, id); err != nil {
		return fmt.Errorf("comprehension generate: set state: %w", err)
	}
	source, err := h.queries.GetTextByID(ctx, session.SourceTextID)
	if err != nil {
		return fmt.Errorf("comprehension generate: load source: %w", err)
	}
	questions, err := h.client.Generate(ctx, source.Content, source.Language, source.TargetLanguage, session.QuestionCount)
	if err != nil {
		_ = h.queries.MarkComprehensionGenerationFailed(ctx, db.MarkComprehensionGenerationFailedParams{ID: id, FailureMessage: pgtype.Text{String: err.Error(), Valid: true}})
		return fmt.Errorf("comprehension generate: provider: %w", err)
	}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("comprehension generate: begin: %w", err)
	}
	defer tx.Rollback(ctx)
	qtx := h.queries.WithTx(tx)
	if err := qtx.DeleteComprehensionQuestions(ctx, id); err != nil {
		return err
	}
	for i, q := range questions {
		if err := qtx.CreateComprehensionQuestion(ctx, db.CreateComprehensionQuestionParams{SessionID: id, Position: int32(i + 1), Prompt: q.Prompt, ReferenceAnswer: q.ReferenceAnswer, Rubric: q.Rubric, Evidence: q.Evidence}); err != nil {
			return err
		}
	}
	if err := qtx.MarkComprehensionGenerated(ctx, id); err != nil {
		return err
	}
	if _, err := qtx.CreateComprehensionAttempt(ctx, db.CreateComprehensionAttemptParams{SessionID: id, UserID: source.UserID, Model: h.model}); err != nil {
		return err
	}
	if err := qtx.TouchThread(ctx, session.ThreadID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (h *Handlers) HandleGrade(ctx context.Context, task *asynq.Task) error {
	var payload jobs.ComprehensionPayload
	if err := json.Unmarshal(task.Payload(), &payload); err != nil {
		return fmt.Errorf("comprehension grade: decode payload: %w", err)
	}
	id, err := parseID(payload.AttemptID)
	if err != nil {
		return err
	}
	attempt, err := h.queries.GetComprehensionAttemptByID(ctx, id)
	if err != nil {
		return fmt.Errorf("comprehension grade: load attempt: %w", err)
	}
	if attempt.Status == db.ComprehensionAttemptStatusGraded {
		return nil
	}
	session, err := h.queries.GetComprehensionSessionByID(ctx, attempt.SessionID)
	if err != nil {
		return fmt.Errorf("comprehension grade: load session: %w", err)
	}
	source, err := h.queries.GetTextByID(ctx, session.SourceTextID)
	if err != nil {
		return fmt.Errorf("comprehension grade: load source: %w", err)
	}
	questions, err := h.queries.ListComprehensionQuestions(ctx, session.ID)
	if err != nil {
		return err
	}
	answers, err := h.queries.ListComprehensionAnswers(ctx, id)
	if err != nil {
		return err
	}
	answerByQuestion := make(map[pgtype.UUID]*db.ComprehensionAnswer, len(answers))
	for _, answer := range answers {
		answerByQuestion[answer.QuestionID] = answer
	}
	inputs := make([]AnswerForGrading, 0, len(questions))
	for _, q := range questions {
		answer := answerByQuestion[q.ID]
		if answer == nil || answer.Answer == "" {
			return fmt.Errorf("comprehension grade: missing answer for question %s", q.ID.String())
		}
		inputs = append(inputs, AnswerForGrading{QuestionID: q.ID.String(), Prompt: q.Prompt, ReferenceAnswer: q.ReferenceAnswer, Rubric: q.Rubric, Evidence: q.Evidence, Answer: answer.Answer})
	}
	grades, err := h.client.Grade(ctx, source.Content, source.Language, source.TargetLanguage, inputs)
	if err != nil {
		_ = h.queries.MarkComprehensionAttemptFailed(ctx, db.MarkComprehensionAttemptFailedParams{ID: id, FailureMessage: pgtype.Text{String: err.Error(), Valid: true}})
		return fmt.Errorf("comprehension grade: provider: %w", err)
	}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	qtx := h.queries.WithTx(tx)
	for _, grade := range grades {
		questionID, err := parseID(grade.QuestionID)
		if err != nil {
			return err
		}
		answer := answerByQuestion[questionID]
		if answer == nil {
			return fmt.Errorf("comprehension grade: unknown question %s", grade.QuestionID)
		}
		if err := qtx.UpsertComprehensionAnswerGrade(ctx, db.UpsertComprehensionAnswerGradeParams{AnswerID: answer.ID, Score: int16(grade.Score), Feedback: grade.Feedback, Correction: grade.Correction, Evidence: grade.Evidence}); err != nil {
			return err
		}
	}
	if err := qtx.MarkComprehensionAttemptGraded(ctx, id); err != nil {
		return err
	}
	if err := qtx.TouchThread(ctx, session.ThreadID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func parseID(value string) (pgtype.UUID, error) {
	id := pgtype.UUID{}
	if err := id.Scan(value); err != nil {
		return id, fmt.Errorf("invalid UUID %q: %w", value, err)
	}
	return id, nil
}
