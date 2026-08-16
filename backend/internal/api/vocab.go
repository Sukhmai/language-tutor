package api

import (
	"context"
	"errors"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sukhmai/language-tutor/internal/apiutil"
	"github.com/sukhmai/language-tutor/internal/auth"
	"github.com/sukhmai/language-tutor/internal/db"
	vocabv1 "github.com/sukhmai/language-tutor/internal/gen/vocab/v1"
	"github.com/sukhmai/language-tutor/internal/gen/vocab/v1/vocabv1connect"
	"github.com/sukhmai/language-tutor/internal/review"
	"github.com/sukhmai/language-tutor/internal/vocab"
)

const (
	defaultReviewLimit = 50
	defaultNewLimit    = 10 // Refold's ~5-10 new words/day guidance
)

type VocabHandler struct {
	db   *db.Queries
	pool *pgxpool.Pool // needed for SubmitAnswer's reschedule+log transaction
}

var _ vocabv1connect.VocabServiceHandler = (*VocabHandler)(nil)

func (h *VocabHandler) SaveWord(ctx context.Context, req *connect.Request[vocabv1.SaveWordRequest]) (*connect.Response[vocabv1.SaveWordResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}

	if req.Msg.TextId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("text_id is required"))
	}

	textID, err := apiutil.ParseUUID(req.Msg.TextId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid text_id"))
	}

	// Ownership check: a user can only save words from their own texts.
	text, err := h.db.GetText(ctx, db.GetTextParams{ID: textID, UserID: userID})
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}

	token, err := h.db.GetTextToken(ctx, db.GetTextTokenParams{TextID: textID, Position: req.Msg.TokenPosition})
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("token not found for text_id/token_position"))
	}

	lemma := strings.ToLower(token.Lemma)
	snippet, snippetStart, snippetEnd := vocab.ExtractSnippetWithOffsets(text.Content, token.StartOffset, token.EndOffset)

	userWord, err := h.db.UpsertUserWord(ctx, db.UpsertUserWordParams{
		UserID:   userID,
		Language: text.Language,
		Lemma:    lemma,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	if err := h.db.InsertWordContext(ctx, db.InsertWordContextParams{
		UserWordID:  userWord.ID,
		TextID:      textID,
		StartOffset: snippetStart,
		EndOffset:   snippetEnd,
		Snippet:     snippet,
	}); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	// Best-effort: not every lemma is in the frequency dictionary.
	var frequencyRank int32
	if freq, err := h.db.GetLemmaFrequency(ctx, db.GetLemmaFrequencyParams{Language: text.Language, Lemma: lemma}); err == nil {
		frequencyRank = freq.Rank
	}

	return connect.NewResponse(&vocabv1.SaveWordResponse{
		Word: userWordToProto(userWord, frequencyRank),
	}), nil
}

func (h *VocabHandler) RemoveWord(ctx context.Context, req *connect.Request[vocabv1.RemoveWordRequest]) (*connect.Response[vocabv1.RemoveWordResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}

	if req.Msg.TextId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("text_id is required"))
	}

	textID, err := apiutil.ParseUUID(req.Msg.TextId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid text_id"))
	}

	// Ownership check: a user can only unsave words from their own texts.
	text, err := h.db.GetText(ctx, db.GetTextParams{ID: textID, UserID: userID})
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}

	token, err := h.db.GetTextToken(ctx, db.GetTextTokenParams{TextID: textID, Position: req.Msg.TokenPosition})
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("token not found for text_id/token_position"))
	}

	lemma := strings.ToLower(token.Lemma)
	if _, err := h.db.DeleteUserWord(ctx, db.DeleteUserWordParams{
		UserID:   userID,
		Language: text.Language,
		Lemma:    lemma,
	}); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	return connect.NewResponse(&vocabv1.RemoveWordResponse{}), nil
}

func (h *VocabHandler) GetSavedLemmas(ctx context.Context, req *connect.Request[vocabv1.GetSavedLemmasRequest]) (*connect.Response[vocabv1.GetSavedLemmasResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}

	if req.Msg.Language == "" || len(req.Msg.Lemmas) == 0 {
		return connect.NewResponse(&vocabv1.GetSavedLemmasResponse{Statuses: map[string]string{}}), nil
	}

	lemmas := make([]string, len(req.Msg.Lemmas))
	for i, lemma := range req.Msg.Lemmas {
		lemmas[i] = strings.ToLower(lemma)
	}

	rows, err := h.db.GetUserWordsByLemmas(ctx, db.GetUserWordsByLemmasParams{
		UserID:   userID,
		Language: req.Msg.Language,
		Lemmas:   lemmas,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	statuses := make(map[string]string, len(rows))
	for _, row := range rows {
		statuses[row.Lemma] = row.Status
	}

	return connect.NewResponse(&vocabv1.GetSavedLemmasResponse{Statuses: statuses}), nil
}

func (h *VocabHandler) ListUserWords(ctx context.Context, req *connect.Request[vocabv1.ListUserWordsRequest]) (*connect.Response[vocabv1.ListUserWordsResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}

	pageSize := req.Msg.PageSize
	if pageSize <= 0 {
		pageSize = defaultPageSize
	}

	params := db.ListUserWordsParams{
		UserID:   userID,
		PageSize: pageSize + 1, // fetch one extra to determine has_next_page
	}

	if req.Msg.CursorTime != "" && req.Msg.CursorId != "" {
		t, err := time.Parse(time.RFC3339, req.Msg.CursorTime)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid cursor_time"))
		}
		params.CursorTime = pgtype.Timestamptz{Time: t, Valid: true}

		cursorID, err := apiutil.ParseUUID(req.Msg.CursorId)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid cursor_id"))
		}
		params.CursorID = cursorID
	}

	rows, err := h.db.ListUserWords(ctx, params)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	hasNextPage := len(rows) > int(pageSize)
	if hasNextPage {
		rows = rows[:pageSize]
	}

	words := make([]*vocabv1.UserWord, len(rows))
	for i, row := range rows {
		var frequencyRank int32
		if freq, err := h.db.GetLemmaFrequency(ctx, db.GetLemmaFrequencyParams{Language: row.Language, Lemma: row.Lemma}); err == nil {
			frequencyRank = freq.Rank
		}
		words[i] = userWordToProto(row, frequencyRank)
	}

	return connect.NewResponse(&vocabv1.ListUserWordsResponse{
		Words:       words,
		HasNextPage: hasNextPage,
	}), nil
}

func (h *VocabHandler) ListDueWords(ctx context.Context, req *connect.Request[vocabv1.ListDueWordsRequest]) (*connect.Response[vocabv1.ListDueWordsResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}

	if req.Msg.Language == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("language is required"))
	}

	reviewLimit := req.Msg.ReviewLimit
	if reviewLimit <= 0 {
		reviewLimit = defaultReviewLimit
	}
	newLimit := req.Msg.NewLimit
	if newLimit <= 0 {
		newLimit = defaultNewLimit
	}

	dueRows, err := h.db.GetDueReviewWords(ctx, db.GetDueReviewWordsParams{UserID: userID, Language: req.Msg.Language, Limit: reviewLimit})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	newRows, err := h.db.GetNewWords(ctx, db.GetNewWordsParams{UserID: userID, Language: req.Msg.Language, Limit: newLimit})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	rows := append(dueRows, newRows...)
	if len(rows) == 0 {
		return connect.NewResponse(&vocabv1.ListDueWordsResponse{}), nil
	}

	ids := make([]pgtype.UUID, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	contexts, err := h.db.GetLatestWordContexts(ctx, ids)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	contextByWord := make(map[pgtype.UUID]*db.WordContext, len(contexts))
	for _, c := range contexts {
		contextByWord[c.UserWordID] = c
	}

	cards := make([]*vocabv1.ReviewCard, 0, len(rows))
	for _, row := range rows {
		wc, ok := contextByWord[row.ID]
		if !ok {
			// A saved word always gets a context at save time, but guard
			// against it anyway rather than quizzing on an empty sentence.
			continue
		}

		var frequencyRank int32
		if freq, err := h.db.GetLemmaFrequency(ctx, db.GetLemmaFrequencyParams{Language: row.Language, Lemma: row.Lemma}); err == nil {
			frequencyRank = freq.Rank
		}

		before, after := splitSnippet(wc.Snippet, wc.StartOffset, wc.EndOffset)
		cards = append(cards, &vocabv1.ReviewCard{
			Word:          userWordToProto(row, frequencyRank),
			SnippetBefore: before,
			SnippetAfter:  after,
		})
	}

	return connect.NewResponse(&vocabv1.ListDueWordsResponse{Cards: cards}), nil
}

func (h *VocabHandler) SubmitAnswer(ctx context.Context, req *connect.Request[vocabv1.SubmitAnswerRequest]) (*connect.Response[vocabv1.SubmitAnswerResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}

	if req.Msg.UserWordId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("user_word_id is required"))
	}
	userWordID, err := apiutil.ParseUUID(req.Msg.UserWordId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid user_word_id"))
	}

	// Ownership check doubles as existence check.
	row, err := h.db.GetUserWord(ctx, db.GetUserWordParams{ID: userWordID, UserID: userID})
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}

	wordContext, err := h.db.GetLatestWordContext(ctx, userWordID)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("word has no captured context to quiz on"))
	}
	runes := []rune(wordContext.Snippet)
	start, end := wordContext.StartOffset, wordContext.EndOffset
	if start < 0 || end > int32(len(runes)) || start > end {
		return nil, connect.NewError(connect.CodeInternal, errors.New("word context has invalid offsets"))
	}
	correctAnswer := string(runes[start:end])

	result := review.Compare(req.Msg.Answer, correctAnswer)

	// CLOSE on a first attempt is the one non-terminal case: no grade
	// committed, nothing revealed, client resubmits with is_retry=true.
	if result == review.Close && !req.Msg.IsRetry {
		return connect.NewResponse(&vocabv1.SubmitAnswerResponse{
			Result: checkResultToProto(result),
		}), nil
	}

	grade := review.GradeAgain
	if result == review.Exact {
		grade = review.GradeGood
	}

	now := time.Now()
	next := review.Schedule(review.Card{
		State:         row.FsrsState,
		Stability:     row.Stability.Float64,
		Difficulty:    row.Difficulty.Float64,
		Reps:          row.Reps,
		Lapses:        row.Lapses,
		ScheduledDays: row.ScheduledDays,
		Due:           row.NextReviewAt.Time,
		LastReview:    row.LastReviewedAt.Time,
	}, grade, now)

	masteryScore := review.MasteryScore(next.Stability)
	status := review.StatusFor(next.Reps, masteryScore)

	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	defer tx.Rollback(ctx)
	qtx := h.db.WithTx(tx)

	updated, err := qtx.UpdateUserWordReview(ctx, db.UpdateUserWordReviewParams{
		ID:             userWordID,
		UserID:         userID,
		Stability:      pgtype.Float8{Float64: next.Stability, Valid: true},
		Difficulty:     pgtype.Float8{Float64: next.Difficulty, Valid: true},
		NextReviewAt:   pgtype.Timestamptz{Time: next.Due, Valid: true},
		Reps:           next.Reps,
		Lapses:         next.Lapses,
		FsrsState:      next.State,
		ScheduledDays:  next.ScheduledDays,
		LastReviewedAt: pgtype.Timestamptz{Time: next.LastReview, Valid: true},
		MasteryScore:   masteryScore,
		Status:         status,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	outcome := 0.0
	if grade == review.GradeGood {
		outcome = 1.0
	}
	var latencyMs pgtype.Int4
	if req.Msg.LatencyMs > 0 {
		latencyMs = pgtype.Int4{Int32: req.Msg.LatencyMs, Valid: true}
	}
	if err := qtx.InsertReviewEvent(ctx, db.InsertReviewEventParams{
		UserWordID: userWordID,
		RecallType: "production",
		Outcome:    outcome,
		LatencyMs:  latencyMs,
	}); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	var frequencyRank int32
	if freq, err := h.db.GetLemmaFrequency(ctx, db.GetLemmaFrequencyParams{Language: updated.Language, Lemma: updated.Lemma}); err == nil {
		frequencyRank = freq.Rank
	}

	resp := &vocabv1.SubmitAnswerResponse{
		Result: checkResultToProto(result),
		Word:   userWordToProto(updated, frequencyRank),
	}
	if result != review.Exact {
		resp.CorrectAnswer = correctAnswer
	}

	return connect.NewResponse(resp), nil
}

func splitSnippet(snippet string, start, end int32) (before, after string) {
	runes := []rune(snippet)
	n := int32(len(runes))
	if start < 0 {
		start = 0
	}
	if end > n {
		end = n
	}
	if start > end {
		start = end
	}
	return string(runes[:start]), string(runes[end:])
}

func checkResultToProto(r review.CheckResult) vocabv1.CheckResult {
	switch r {
	case review.Exact:
		return vocabv1.CheckResult_CHECK_RESULT_EXACT
	case review.Close:
		return vocabv1.CheckResult_CHECK_RESULT_CLOSE
	default:
		return vocabv1.CheckResult_CHECK_RESULT_INCORRECT
	}
}

func userWordToProto(row *db.UserWord, frequencyRank int32) *vocabv1.UserWord {
	word := &vocabv1.UserWord{
		Id:            row.ID.String(),
		Language:      row.Language,
		Lemma:         row.Lemma,
		Status:        row.Status,
		CreatedAt:     row.CreatedAt.Time.Format(time.RFC3339),
		FrequencyRank: frequencyRank,
		MasteryScore:  row.MasteryScore,
	}
	if row.NextReviewAt.Valid {
		word.NextReviewAt = row.NextReviewAt.Time.Format(time.RFC3339)
	}
	return word
}
