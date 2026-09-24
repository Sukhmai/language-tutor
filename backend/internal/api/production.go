package api

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"unicode/utf8"

	"connectrpc.com/connect"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/apiutil"
	"github.com/sukhmai/language-tutor/internal/auth"
	"github.com/sukhmai/language-tutor/internal/db"
	vocabv1 "github.com/sukhmai/language-tutor/internal/gen/vocab/v1"
	"github.com/sukhmai/language-tutor/internal/jobs"
)

const maxProductionAnswerRunes = 1000

func productionAttemptToProto(attempt *db.ProductionAttempt) *vocabv1.ProductionAttempt {
	if attempt == nil {
		return nil
	}
	result := &vocabv1.ProductionAttempt{
		Id: attempt.ID.String(), Status: attempt.Status, Answer: attempt.Answer,
		DetailBonus: attempt.DetailBonus, AmbitionBonus: attempt.AmbitionBonus,
		Feedback: attempt.Feedback, Correction: attempt.Correction,
	}
	if attempt.TargetUseOutcome.Valid {
		result.TargetUseOutcome = attempt.TargetUseOutcome.Float64
	}
	if attempt.TaskFulfilled.Valid {
		result.TaskFulfilled = attempt.TaskFulfilled.Bool
	}
	if attempt.TotalPoints.Valid {
		result.TotalPoints = int32(attempt.TotalPoints.Int16)
	}
	return result
}

func (h *VocabHandler) SubmitProduction(ctx context.Context, req *connect.Request[vocabv1.SubmitProductionRequest]) (*connect.Response[vocabv1.SubmitProductionResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	attemptID, err := apiutil.ParseUUID(req.Msg.ProductionAttemptId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid production_attempt_id"))
	}
	itemID, err := apiutil.ParseUUID(req.Msg.PracticeSessionItemId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid practice_session_item_id"))
	}
	answer := strings.TrimSpace(req.Msg.Answer)
	if !req.Msg.Skipped && (answer == "" || utf8.RuneCountInString(answer) > maxProductionAnswerRunes) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("production answer must be between 1 and 1000 characters"))
	}
	feedbackLanguage := strings.TrimSpace(req.Msg.FeedbackLanguage)
	if feedbackLanguage == "" {
		feedbackLanguage = "en"
	}

	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	defer tx.Rollback(ctx)
	qtx := h.db.WithTx(tx)
	var attempt *db.ProductionAttempt
	if req.Msg.Skipped {
		attempt, err = qtx.SkipProductionAttempt(ctx, db.SkipProductionAttemptParams{ID: attemptID, UserID: userID})
	} else {
		attempt, err = qtx.QueueProductionAttempt(ctx, db.QueueProductionAttemptParams{
			ID: attemptID, UserID: userID, Answer: answer, FeedbackLanguage: feedbackLanguage,
		})
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("production attempt is not active"))
	}
	sessionID, err := qtx.CompleteProductionSessionItem(ctx, db.CompleteProductionSessionItemParams{
		ID: itemID, UserID: userID, ProductionAttemptID: attemptID,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("production session item is not active"))
	}
	if err := qtx.CompletePracticeSessionIfFinished(ctx, sessionID); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	event := "production attempt submitted"
	if req.Msg.Skipped {
		event = "production attempt skipped"
	}
	h.analytics.Capture(userID.String(), event, map[string]any{
		"production_attempt_id": attempt.ID.String(), "practice_session_id": sessionID.String(),
		"language": attempt.Language, "target_language": attempt.TargetLanguage,
		"feedback_language": feedbackLanguage,
	})

	if !req.Msg.Skipped {
		err := jobs.EnqueueProductionGrade(ctx, h.jobsClient, attempt.ID.String(),
			asynq.MaxRetry(4), asynq.Timeout(30), asynq.TaskID("grade-production:"+attempt.ID.String()))
		if err != nil {
			slog.Error("vocab: enqueue production grade", "attempt_id", attempt.ID.String(), "err", err)
			_ = h.db.FailProductionAttempt(ctx, db.FailProductionAttemptParams{
				ID: attempt.ID, FailureMessage: pgtype.Text{String: err.Error(), Valid: true},
			})
			attempt.Status = "failed"
		}
	}
	return connect.NewResponse(&vocabv1.SubmitProductionResponse{Attempt: productionAttemptToProto(attempt)}), nil
}

func (h *VocabHandler) GetProductionAttempt(ctx context.Context, req *connect.Request[vocabv1.GetProductionAttemptRequest]) (*connect.Response[vocabv1.GetProductionAttemptResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	attemptID, err := apiutil.ParseUUID(req.Msg.ProductionAttemptId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid production_attempt_id"))
	}
	attempt, err := h.db.GetProductionAttempt(ctx, db.GetProductionAttemptParams{ID: attemptID, UserID: userID})
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	return connect.NewResponse(&vocabv1.GetProductionAttemptResponse{Attempt: productionAttemptToProto(attempt)}), nil
}
