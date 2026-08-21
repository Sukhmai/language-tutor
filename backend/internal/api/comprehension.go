package api

import (
	"context"
	"errors"
	"strings"

	"connectrpc.com/connect"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/apiutil"
	"github.com/sukhmai/language-tutor/internal/auth"
	"github.com/sukhmai/language-tutor/internal/db"
	comprehensionv1 "github.com/sukhmai/language-tutor/internal/gen/comprehension/v1"
	"github.com/sukhmai/language-tutor/internal/gen/comprehension/v1/comprehensionv1connect"
	"github.com/sukhmai/language-tutor/internal/jobs"
)

const defaultComprehensionQuestionCount int32 = 5

type ComprehensionHandler struct {
	db         *db.Queries
	jobsClient *asynq.Client
}

var _ comprehensionv1connect.ComprehensionServiceHandler = (*ComprehensionHandler)(nil)

func (h *ComprehensionHandler) CreateSession(ctx context.Context, req *connect.Request[comprehensionv1.CreateSessionRequest]) (*connect.Response[comprehensionv1.CreateSessionResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	threadID, err := apiutil.ParseUUID(req.Msg.ThreadId)
	if err != nil {
		return nil, invalidArgument("invalid thread_id")
	}
	if existing, err := h.db.GetComprehensionSessionForThread(ctx, db.GetComprehensionSessionForThreadParams{ThreadID: threadID, UserID: userID}); err == nil {
		return connect.NewResponse(&comprehensionv1.CreateSessionResponse{Session: h.sessionToProto(ctx, existing, userID)}), nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	source, err := h.db.GetSourceTextForThread(ctx, db.GetSourceTextForThreadParams{ThreadID: threadID, UserID: userID})
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	if source.Content == "" || (source.Source == "youtube" && !source.TranscriptFormattedAt.Valid) {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("source material is still processing"))
	}
	count := req.Msg.QuestionCount
	if count == 0 {
		count = defaultComprehensionQuestionCount
	}
	if count < 1 || count > 10 {
		return nil, invalidArgument("question_count must be between 1 and 10")
	}
	session, err := h.db.CreateComprehensionSession(ctx, db.CreateComprehensionSessionParams{ThreadID: threadID, SourceTextID: source.ID, QuestionCount: count})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	_ = h.db.TouchThread(ctx, threadID)
	_ = jobs.EnqueueComprehension(ctx, h.jobsClient, jobs.TypeGenerateComprehension, session.ID.String(), "", asynq.MaxRetry(6))
	return connect.NewResponse(&comprehensionv1.CreateSessionResponse{Session: h.sessionToProto(ctx, session, userID)}), nil
}

func (h *ComprehensionHandler) GetSession(ctx context.Context, req *connect.Request[comprehensionv1.GetSessionRequest]) (*connect.Response[comprehensionv1.GetSessionResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	threadID, err := apiutil.ParseUUID(req.Msg.ThreadId)
	if err != nil {
		return nil, invalidArgument("invalid thread_id")
	}
	session, err := h.db.GetComprehensionSessionForThread(ctx, db.GetComprehensionSessionForThreadParams{ThreadID: threadID, UserID: userID})
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	return connect.NewResponse(&comprehensionv1.GetSessionResponse{Session: h.sessionToProto(ctx, session, userID)}), nil
}

func (h *ComprehensionHandler) SaveDraftAnswers(ctx context.Context, req *connect.Request[comprehensionv1.SaveDraftAnswersRequest]) (*connect.Response[comprehensionv1.SaveDraftAnswersResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	attempt, err := h.attemptForUser(ctx, req.Msg.AttemptId, userID)
	if err != nil {
		return nil, err
	}
	if attempt.Status != db.ComprehensionAttemptStatusDraft {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("answers can no longer be edited"))
	}
	questions, err := h.db.ListComprehensionQuestions(ctx, attempt.SessionID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	valid := questionIDs(questions)
	for _, answer := range req.Msg.Answers {
		questionID, err := apiutil.ParseUUID(answer.QuestionId)
		if err != nil || !valid[questionID] {
			return nil, invalidArgument("answer references an unknown question")
		}
		if err := h.db.UpsertComprehensionAnswer(ctx, db.UpsertComprehensionAnswerParams{AttemptID: attempt.ID, QuestionID: questionID, Answer: answer.Answer}); err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
	}
	session, err := h.db.GetComprehensionSessionByID(ctx, attempt.SessionID)
	if err == nil {
		_ = h.db.TouchThread(ctx, session.ThreadID)
	}
	return connect.NewResponse(&comprehensionv1.SaveDraftAnswersResponse{Attempt: h.attemptToProto(ctx, attempt)}), nil
}

func (h *ComprehensionHandler) SubmitAttempt(ctx context.Context, req *connect.Request[comprehensionv1.SubmitAttemptRequest]) (*connect.Response[comprehensionv1.SubmitAttemptResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	attempt, err := h.attemptForUser(ctx, req.Msg.AttemptId, userID)
	if err != nil {
		return nil, err
	}
	if attempt.Status != db.ComprehensionAttemptStatusDraft {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("attempt is not a draft"))
	}
	questions, err := h.db.ListComprehensionQuestions(ctx, attempt.SessionID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	answers, err := h.db.ListComprehensionAnswers(ctx, attempt.ID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	filled := make(map[pgtype.UUID]bool, len(answers))
	for _, answer := range answers {
		filled[answer.QuestionID] = strings.TrimSpace(answer.Answer) != ""
	}
	for _, question := range questions {
		if !filled[question.ID] {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("answer every question before submitting"))
		}
	}
	changed, err := h.db.MarkComprehensionAttemptGrading(ctx, attempt.ID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if changed != 1 {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("attempt is not a draft"))
	}
	if session, err := h.db.GetComprehensionSessionByID(ctx, attempt.SessionID); err == nil {
		_ = h.db.TouchThread(ctx, session.ThreadID)
	}
	_ = jobs.EnqueueComprehension(ctx, h.jobsClient, jobs.TypeGradeComprehension, "", attempt.ID.String(), asynq.MaxRetry(6))
	attempt.Status = db.ComprehensionAttemptStatusGrading
	return connect.NewResponse(&comprehensionv1.SubmitAttemptResponse{Attempt: h.attemptToProto(ctx, attempt)}), nil
}

func (h *ComprehensionHandler) CreateRetryAttempt(ctx context.Context, req *connect.Request[comprehensionv1.CreateRetryAttemptRequest]) (*connect.Response[comprehensionv1.CreateRetryAttemptResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	threadID, err := apiutil.ParseUUID(req.Msg.ThreadId)
	if err != nil {
		return nil, invalidArgument("invalid thread_id")
	}
	session, err := h.db.GetComprehensionSessionForThread(ctx, db.GetComprehensionSessionForThreadParams{ThreadID: threadID, UserID: userID})
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	latest, err := h.db.GetLatestComprehensionAttempt(ctx, db.GetLatestComprehensionAttemptParams{SessionID: session.ID, UserID: userID})
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("questions are not ready"))
	}
	if latest.Status == db.ComprehensionAttemptStatusDraft || latest.Status == db.ComprehensionAttemptStatusGrading {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("finish the current attempt first"))
	}
	attempt, err := h.db.CreateComprehensionAttempt(ctx, db.CreateComprehensionAttemptParams{SessionID: session.ID, UserID: userID})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	_ = h.db.TouchThread(ctx, threadID)
	return connect.NewResponse(&comprehensionv1.CreateRetryAttemptResponse{Attempt: h.attemptToProto(ctx, attempt)}), nil
}

func (h *ComprehensionHandler) RetryGeneration(ctx context.Context, req *connect.Request[comprehensionv1.RetryGenerationRequest]) (*connect.Response[comprehensionv1.RetryGenerationResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	threadID, err := apiutil.ParseUUID(req.Msg.ThreadId)
	if err != nil {
		return nil, invalidArgument("invalid thread_id")
	}
	session, err := h.db.GetComprehensionSessionForThread(ctx, db.GetComprehensionSessionForThreadParams{ThreadID: threadID, UserID: userID})
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	if session.GenerationStatus != db.ComprehensionGenerationStatusFailed {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("generation is not failed"))
	}
	if err := h.db.SetComprehensionGenerating(ctx, session.ID); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	session.GenerationStatus = db.ComprehensionGenerationStatusGenerating
	_ = jobs.EnqueueComprehension(ctx, h.jobsClient, jobs.TypeGenerateComprehension, session.ID.String(), "", asynq.MaxRetry(6))
	return connect.NewResponse(&comprehensionv1.RetryGenerationResponse{Session: h.sessionToProto(ctx, session, userID)}), nil
}

func (h *ComprehensionHandler) attemptForUser(ctx context.Context, rawID string, userID pgtype.UUID) (*db.ComprehensionAttempt, error) {
	id, err := apiutil.ParseUUID(rawID)
	if err != nil {
		return nil, invalidArgument("invalid attempt_id")
	}
	attempt, err := h.db.GetComprehensionAttemptForUser(ctx, db.GetComprehensionAttemptForUserParams{ID: id, UserID: userID})
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	return attempt, nil
}

func (h *ComprehensionHandler) sessionToProto(ctx context.Context, session *db.ComprehensionSession, userID pgtype.UUID) *comprehensionv1.Session {
	out := &comprehensionv1.Session{Id: session.ID.String(), ThreadId: session.ThreadID.String(), GenerationStatus: string(session.GenerationStatus), FailureMessage: session.FailureMessage.String}
	if session.GenerationStatus != db.ComprehensionGenerationStatusReady {
		return out
	}
	questions, err := h.db.ListComprehensionQuestions(ctx, session.ID)
	if err == nil {
		out.Questions = make([]*comprehensionv1.Question, len(questions))
		for i, q := range questions {
			out.Questions[i] = &comprehensionv1.Question{Id: q.ID.String(), Position: q.Position, Prompt: q.Prompt}
		}
	}
	attempt, err := h.db.GetLatestComprehensionAttempt(ctx, db.GetLatestComprehensionAttemptParams{SessionID: session.ID, UserID: userID})
	if err == nil {
		out.Attempt = h.attemptToProto(ctx, attempt)
	}
	return out
}

func (h *ComprehensionHandler) attemptToProto(ctx context.Context, attempt *db.ComprehensionAttempt) *comprehensionv1.Attempt {
	out := &comprehensionv1.Attempt{Id: attempt.ID.String(), Status: string(attempt.Status), OverallFeedback: attempt.OverallFeedback, FailureMessage: attempt.FailureMessage.String}
	answers, err := h.db.ListComprehensionAnswers(ctx, attempt.ID)
	if err != nil {
		return out
	}
	answerByID := make(map[pgtype.UUID]*db.ComprehensionAnswer, len(answers))
	out.Answers = make([]*comprehensionv1.Answer, len(answers))
	for i, answer := range answers {
		answerByID[answer.ID] = answer
		out.Answers[i] = &comprehensionv1.Answer{QuestionId: answer.QuestionID.String(), Answer: answer.Answer}
	}
	if attempt.Status != db.ComprehensionAttemptStatusGraded {
		return out
	}
	grades, err := h.db.ListComprehensionGrades(ctx, attempt.ID)
	if err != nil {
		return out
	}
	out.Grades = make([]*comprehensionv1.Grade, 0, len(grades))
	for _, grade := range grades {
		if answer := answerByID[grade.AnswerID]; answer != nil {
			out.Grades = append(out.Grades, &comprehensionv1.Grade{QuestionId: answer.QuestionID.String(), Score: int32(grade.Score), Feedback: grade.Feedback, Correction: grade.Correction, Evidence: grade.Evidence})
		}
	}
	return out
}

func questionIDs(questions []*db.ComprehensionQuestion) map[pgtype.UUID]bool {
	ids := make(map[pgtype.UUID]bool, len(questions))
	for _, question := range questions {
		ids[question.ID] = true
	}
	return ids
}

func invalidArgument(message string) error {
	return connect.NewError(connect.CodeInvalidArgument, errors.New(message))
}
