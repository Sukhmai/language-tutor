package api

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"math/rand"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sukhmai/language-tutor/internal/apiutil"
	"github.com/sukhmai/language-tutor/internal/auth"
	"github.com/sukhmai/language-tutor/internal/db"
	vocabv1 "github.com/sukhmai/language-tutor/internal/gen/vocab/v1"
	"github.com/sukhmai/language-tutor/internal/gen/vocab/v1/vocabv1connect"
	"github.com/sukhmai/language-tutor/internal/jobs"
	"github.com/sukhmai/language-tutor/internal/review"
	"github.com/sukhmai/language-tutor/internal/vocab"
	"github.com/sukhmai/language-tutor/internal/vocab/irt"
)

const (
	defaultReviewLimit = 50
	defaultNewLimit    = 10 // Refold's ~5-10 new words/day guidance

	backfillContextLimit  = 5 // other-occurrence rows pulled at save time
	distractorCount       = 3 // wrong options alongside the correct translation
	minRecognitionMastery = 0.1
	baseRecognitionChance = 0.5
	masteryWeight         = 0.4

	// vocabAbilityZScore is used to turn theta_se into the confidence
	// range shown to the user (VocabAbility.estimated_rank_low/high) -- a
	// ~95% interval, same z-score vocab.ConfidentKnownRank uses for its
	// conservative lower bound.
	vocabAbilityZScore = 1.96
)

type VocabHandler struct {
	db         *db.Queries
	pool       *pgxpool.Pool // needed for SubmitAnswer's reschedule+log transaction
	jobsClient *asynq.Client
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
		UserWordID:      userWord.ID,
		TextID:          textID,
		StartOffset:     snippetStart,
		EndOffset:       snippetEnd,
		TokenPosition:   token.Position,
		Snippet:         snippet,
		Pos:             token.Pos,
		Translation:     token.Translation,
		AltTranslations: token.AltTranslations,
	}); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	// Best-effort backfill: pull in a few other occurrences of this lemma
	// from the user's already-analyzed texts, so recall has more than one
	// sentence to draw from immediately rather than waiting for the lemma
	// to happen to reappear in a future text. One-shot cost at save time,
	// never blocks the save itself.
	h.backfillContexts(ctx, userWord.ID, userID, text.Language, lemma, textID)

	// Fire-and-forget: embeds the word (lemma + an example sentence) so
	// chat can later retrieve it by topical relevance instead of only
	// recency. Never blocks the save; error intentionally discarded.
	_ = jobs.EnqueueEmbedWord(ctx, h.jobsClient, userWord.ID.String(), asynq.MaxRetry(6))

	// Best-effort: not every lemma is in the frequency dictionary.
	var frequencyRank int32
	if freq, err := h.db.GetLemmaFrequency(ctx, db.GetLemmaFrequencyParams{Language: text.Language, Lemma: lemma}); err == nil {
		frequencyRank = freq.Rank
	}

	translations, err := h.resolveWordTranslations(ctx, text.Language, []*db.UserWord{userWord})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	return connect.NewResponse(&vocabv1.SaveWordResponse{
		Word: userWordToProto(userWord, frequencyRank, translations[userWord.ID]),
	}), nil
}

// backfillContexts pulls in up to backfillContextLimit other occurrences
// of lemma from userID's already-analyzed texts (excluding savedFromTextID,
// whose context was already inserted by the caller) so recall has more
// than one sentence to draw from right away. Best-effort: logs and
// returns on any error rather than failing the save that triggered it.
func (h *VocabHandler) backfillContexts(ctx context.Context, userWordID, userID pgtype.UUID, language, lemma string, savedFromTextID pgtype.UUID) {
	tokens, err := h.db.FindOtherLemmaOccurrences(ctx, db.FindOtherLemmaOccurrencesParams{
		UserID:   userID,
		Language: language,
		Lower:    lemma,
		TextID:   savedFromTextID,
		Limit:    backfillContextLimit,
	})
	if err != nil {
		slog.Error("vocab: backfill lookup failed", "lemma", lemma, "err", err)
		return
	}

	for _, tok := range tokens {
		srcText, err := h.db.GetText(ctx, db.GetTextParams{ID: tok.TextID, UserID: userID})
		if err != nil {
			continue
		}
		snippet, start, end := vocab.ExtractSnippetWithOffsets(srcText.Content, tok.StartOffset, tok.EndOffset)
		if err := h.db.InsertWordContext(ctx, db.InsertWordContextParams{
			UserWordID:      userWordID,
			TextID:          tok.TextID,
			StartOffset:     start,
			EndOffset:       end,
			TokenPosition:   tok.Position,
			Snippet:         snippet,
			Pos:             tok.Pos,
			Translation:     tok.Translation,
			AltTranslations: tok.AltTranslations,
		}); err != nil {
			slog.Error("vocab: backfill insert failed", "lemma", lemma, "err", err)
		}
	}

	if err := h.db.TrimWordContexts(ctx, db.TrimWordContextsParams{UserWordID: userWordID, Limit: vocab.MaxContextsPerWord}); err != nil {
		slog.Error("vocab: backfill trim failed", "lemma", lemma, "err", err)
	}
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

// ListUserWords backs the vocab dashboard's word list: search/status
// filters plus one of four sorts (see WordSort), each keyset-paginated on
// its own column -- see db/queries/vocab.sql's ListUserWordsBy* queries
// for why this is four queries instead of one dynamic ORDER BY.
func (h *VocabHandler) ListUserWords(ctx context.Context, req *connect.Request[vocabv1.ListUserWordsRequest]) (*connect.Response[vocabv1.ListUserWordsResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	if req.Msg.Language == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("language is required"))
	}

	pageSize := req.Msg.PageSize
	if pageSize <= 0 {
		pageSize = defaultPageSize
	}
	hasCursor := req.Msg.CursorId != ""
	var cursorID pgtype.UUID
	if hasCursor {
		cursorID, err = apiutil.ParseUUID(req.Msg.CursorId)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid cursor_id"))
		}
	}

	search := strings.ToLower(req.Msg.Search)
	statuses := req.Msg.Statuses
	if statuses == nil {
		statuses = []string{}
	}
	fetchLimit := pageSize + 1 // fetch one extra to determine has_next_page

	var rows []*db.UserWord
	switch req.Msg.Sort {
	case vocabv1.WordSort_WORD_SORT_MASTERY_ASC, vocabv1.WordSort_WORD_SORT_MASTERY_DESC:
		var cursorMastery pgtype.Float8
		if hasCursor {
			if req.Msg.CursorValue == "" {
				return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("cursor_value is required for mastery sorts"))
			}
			m, err := strconv.ParseFloat(req.Msg.CursorValue, 64)
			if err != nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid cursor_value"))
			}
			cursorMastery = pgtype.Float8{Float64: m, Valid: true}
		}
		if req.Msg.Sort == vocabv1.WordSort_WORD_SORT_MASTERY_ASC {
			rows, err = h.db.ListUserWordsByMasteryAsc(ctx, db.ListUserWordsByMasteryAscParams{
				UserID: userID, Language: req.Msg.Language, Search: search, Statuses: statuses,
				CursorMastery: cursorMastery, CursorID: cursorID, PageSize: fetchLimit,
			})
		} else {
			rows, err = h.db.ListUserWordsByMasteryDesc(ctx, db.ListUserWordsByMasteryDescParams{
				UserID: userID, Language: req.Msg.Language, Search: search, Statuses: statuses,
				CursorMastery: cursorMastery, CursorID: cursorID, PageSize: fetchLimit,
			})
		}

	case vocabv1.WordSort_WORD_SORT_NEXT_REVIEW:
		var cursorNextReview pgtype.Timestamptz
		if hasCursor && req.Msg.CursorValue != "" {
			t, err := time.Parse(time.RFC3339Nano, req.Msg.CursorValue)
			if err != nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid cursor_value"))
			}
			cursorNextReview = pgtype.Timestamptz{Time: t, Valid: true}
		}
		rows, err = h.db.ListUserWordsByNextReview(ctx, db.ListUserWordsByNextReviewParams{
			UserID: userID, Language: req.Msg.Language, Search: search, Statuses: statuses,
			HasCursor: hasCursor, CursorNextReview: cursorNextReview, CursorID: cursorID, PageSize: fetchLimit,
		})

	default: // WORD_SORT_UNSPECIFIED: recency
		var cursorTime pgtype.Timestamptz
		if hasCursor {
			if req.Msg.CursorValue == "" {
				return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("cursor_value is required"))
			}
			t, err := time.Parse(time.RFC3339Nano, req.Msg.CursorValue)
			if err != nil {
				return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid cursor_value"))
			}
			cursorTime = pgtype.Timestamptz{Time: t, Valid: true}
		}
		rows, err = h.db.ListUserWordsByRecency(ctx, db.ListUserWordsByRecencyParams{
			UserID: userID, Language: req.Msg.Language, Search: search, Statuses: statuses,
			CursorTime: cursorTime, CursorID: cursorID, PageSize: fetchLimit,
		})
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	hasNextPage := len(rows) > int(pageSize)
	if hasNextPage {
		rows = rows[:pageSize]
	}

	translations, err := h.resolveWordTranslations(ctx, req.Msg.Language, rows)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	words := make([]*vocabv1.UserWord, len(rows))
	for i, row := range rows {
		var frequencyRank int32
		if freq, err := h.db.GetLemmaFrequency(ctx, db.GetLemmaFrequencyParams{Language: row.Language, Lemma: row.Lemma}); err == nil {
			frequencyRank = freq.Rank
		}
		words[i] = userWordToProto(row, frequencyRank, translations[row.ID])
	}

	return connect.NewResponse(&vocabv1.ListUserWordsResponse{
		Words:       words,
		HasNextPage: hasNextPage,
	}), nil
}

// GetVocabStats feeds the vocab dashboard's progress bar (CEFR markers +
// effective vocabulary size) and status-tier breakdown.
func (h *VocabHandler) GetVocabStats(ctx context.Context, req *connect.Request[vocabv1.GetVocabStatsRequest]) (*connect.Response[vocabv1.GetVocabStatsResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	if req.Msg.Language == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("language is required"))
	}

	counts, err := h.db.CountUserWordsByStatus(ctx, db.CountUserWordsByStatusParams{UserID: userID, Language: req.Msg.Language})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	statusCounts := make(map[string]int32, len(counts))
	for _, c := range counts {
		statusCounts[c.Status] = c.Count
	}

	effectiveKnown, err := h.db.SumUserWordsMastery(ctx, db.SumUserWordsMasteryParams{UserID: userID, Language: req.Msg.Language})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	markers := vocab.CEFRMarkers(req.Msg.Language)
	cefrMarkers := make([]*vocabv1.CEFRMarker, len(markers))
	for i, m := range markers {
		cefrMarkers[i] = &vocabv1.CEFRMarker{Level: m.Level, WordCount: m.WordCount}
	}

	stats := &vocabv1.VocabStats{
		StatusCounts:        statusCounts,
		EffectiveKnownWords: effectiveKnown,
		CefrMarkers:         cefrMarkers,
	}
	if ability, err := h.db.GetUserVocabAbility(ctx, db.GetUserVocabAbilityParams{UserID: userID, Language: req.Msg.Language}); err == nil {
		stats.Ability = vocabAbilityToProto(ability.Theta, ability.ThetaSe)
		stats.HasAbility = true
	}

	return connect.NewResponse(&vocabv1.GetVocabStatsResponse{Stats: stats}), nil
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
	// Random, not latest -- recall should draw from every place the word
	// has appeared, not always the same sentence.
	contexts, err := h.db.GetRandomWordContexts(ctx, ids)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	contextByWord := make(map[pgtype.UUID]*db.WordContext, len(contexts))
	for _, c := range contexts {
		contextByWord[c.UserWordID] = c
	}

	// One pass to resolve frequency ranks and build the distractor pool
	// recognition-mode cards draw wrong options from (other due words'
	// translations, from this same batch).
	frequencyRanks := make(map[pgtype.UUID]int32, len(rows))
	pool := make([]vocab.DistractorCandidate, 0, len(rows))
	for _, row := range rows {
		wc, ok := contextByWord[row.ID]
		if !ok {
			continue
		}
		var rank int32
		if freq, err := h.db.GetLemmaFrequency(ctx, db.GetLemmaFrequencyParams{Language: row.Language, Lemma: row.Lemma}); err == nil {
			rank = freq.Rank
		}
		frequencyRanks[row.ID] = rank
		if wc.Translation != "" {
			pool = append(pool, vocab.DistractorCandidate{
				Lemma: row.Lemma, Translation: wc.Translation, FrequencyRank: rank, Pos: wc.Pos,
			})
		}
	}

	cards := make([]*vocabv1.ReviewCard, 0, len(rows))
	for _, row := range rows {
		wc, ok := contextByWord[row.ID]
		if !ok {
			// A saved word always gets a context at save time, but guard
			// against it anyway rather than quizzing on an empty sentence.
			continue
		}

		card := &vocabv1.ReviewCard{
			Word: userWordToProto(row, frequencyRanks[row.ID], wordTranslation{
				Translation:     wc.Translation,
				AltTranslations: wc.AltTranslations,
			}),
			Mode:          vocabv1.ReviewMode_REVIEW_MODE_RECALL,
			WordContextId: wc.ID.String(),
		}

		if wc.Translation != "" && rand.Float64() < recognitionChance(row.MasteryScore) {
			target := vocab.DistractorCandidate{
				Lemma: row.Lemma, Translation: wc.Translation, FrequencyRank: frequencyRanks[row.ID], Pos: wc.Pos,
			}
			if options, ok := vocab.BuildOptions(pool, target, distractorCount); ok {
				card.Mode = vocabv1.ReviewMode_REVIEW_MODE_RECOGNITION
				card.Options = options
			}
		}

		if card.Mode == vocabv1.ReviewMode_REVIEW_MODE_RECALL {
			before, after := splitSnippet(wc.Snippet, wc.StartOffset, wc.EndOffset)
			card.SnippetBefore = before
			card.SnippetAfter = after
		}

		cards = append(cards, card)
	}

	return connect.NewResponse(&vocabv1.ListDueWordsResponse{Cards: cards}), nil
}

// recognitionChance is the probability a due card is shown as a
// recognition (multiple-choice meaning check) rather than recall
// (fill-the-blank) card. Starts near baseRecognitionChance for new/
// low-mastery words, tapers toward minRecognitionMastery as mastery grows
// -- never fully stops, so meaning gets re-checked "every once in a while"
// even for well-known words.
func recognitionChance(masteryScore float64) float64 {
	p := baseRecognitionChance - masteryWeight*masteryScore
	if p < minRecognitionMastery {
		return minRecognitionMastery
	}
	if p > baseRecognitionChance {
		return baseRecognitionChance
	}
	return p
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
	if req.Msg.WordContextId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("word_context_id is required"))
	}
	wordContextID, err := apiutil.ParseUUID(req.Msg.WordContextId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid word_context_id"))
	}

	// Ownership check doubles as existence check.
	row, err := h.db.GetUserWord(ctx, db.GetUserWordParams{ID: userWordID, UserID: userID})
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}

	// Grade against the exact context the card was built from, not
	// "latest"/"random" fetched again -- ListDueWords draws a random
	// context per card, so an independent re-fetch here could silently
	// disagree with what the client was actually shown.
	wordContext, err := h.db.GetWordContextByID(ctx, db.GetWordContextByIDParams{ID: wordContextID, UserWordID: userWordID})
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("word context not found"))
	}

	var (
		result        review.CheckResult
		grade         review.Grade
		recallType    string
		correctAnswer string
	)

	switch req.Msg.Mode {
	case vocabv1.ReviewMode_REVIEW_MODE_RECOGNITION:
		recallType = "recognition"
		correctAnswer = wordContext.Translation
		if review.MatchesTranslation(req.Msg.Answer, wordContext.Translation, wordContext.AltTranslations) {
			result = review.Exact
			grade = review.GradeHard // weaker evidence than recall -- smaller stability gain
		} else {
			result = review.Incorrect
			grade = review.GradeAgain
		}

	default: // REVIEW_MODE_RECALL
		recallType = "recall"
		runes := []rune(wordContext.Snippet)
		start, end := wordContext.StartOffset, wordContext.EndOffset
		if start < 0 || end > int32(len(runes)) || start > end {
			return nil, connect.NewError(connect.CodeInternal, errors.New("word context has invalid offsets"))
		}
		correctAnswer = string(runes[start:end])

		result = review.Compare(req.Msg.Answer, correctAnswer)

		// CLOSE on a first attempt is the one non-terminal case: no grade
		// committed, nothing revealed, client resubmits with is_retry=true.
		if result == review.Close && !req.Msg.IsRetry {
			return connect.NewResponse(&vocabv1.SubmitAnswerResponse{
				Result: checkResultToProto(result),
			}), nil
		}

		grade = review.GradeAgain
		if result == review.Exact {
			grade = review.GradeGood
		}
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
	if result == review.Exact {
		outcome = 1.0
	}
	var latencyMs pgtype.Int4
	if req.Msg.LatencyMs > 0 {
		latencyMs = pgtype.Int4{Int32: req.Msg.LatencyMs, Valid: true}
	}
	if err := qtx.InsertReviewEvent(ctx, db.InsertReviewEventParams{
		UserWordID: userWordID,
		RecallType: recallType,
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
	translations, err := h.resolveWordTranslations(ctx, updated.Language, []*db.UserWord{updated})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	resp := &vocabv1.SubmitAnswerResponse{
		Result: checkResultToProto(result),
		Word:   userWordToProto(updated, frequencyRank, translations[updated.ID]),
	}
	if result != review.Exact {
		resp.CorrectAnswer = correctAnswer
	}

	return connect.NewResponse(resp), nil
}

// StartVocabProbe samples a batch of real-word + pseudoword items for a
// Yes/No vocabulary probe (see internal/vocab/probe.go): the client shows
// each item as a fast "do you know this" tap, with no per-item round trip.
// If the user already has a persisted ability estimate, sampling is
// centered around it so a repeat session refines the estimate instead of
// re-covering the whole frequency range.
func (h *VocabHandler) StartVocabProbe(ctx context.Context, req *connect.Request[vocabv1.StartVocabProbeRequest]) (*connect.Response[vocabv1.StartVocabProbeResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	if req.Msg.Language == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("language is required"))
	}

	batchSize := req.Msg.BatchSize
	if batchSize <= 0 {
		batchSize = vocab.DefaultProbeBatchSize
	}

	var centerTheta *float64
	if ability, err := h.db.GetUserVocabAbility(ctx, db.GetUserVocabAbilityParams{UserID: userID, Language: req.Msg.Language}); err == nil {
		centerTheta = &ability.Theta
	}

	bands := vocab.ProbeBands(centerTheta)
	realPerBand, pseudoPerBand := vocab.BandItemCounts(len(bands), batchSize)

	items := make([]*vocabv1.ProbeItem, 0, batchSize)
	for _, band := range bands {
		realRows, err := h.db.SampleLemmasInRankRange(ctx, db.SampleLemmasInRankRangeParams{
			Language: req.Msg.Language, Limit: realPerBand, MinRank: band.MinRank, MaxRank: band.MaxRank,
		})
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		for _, row := range realRows {
			items = append(items, &vocabv1.ProbeItem{ItemType: vocab.ProbeItemWord, Form: row.Lemma})
		}

		pseudoRows, err := h.db.SamplePseudowordsByDifficulty(ctx, db.SamplePseudowordsByDifficultyParams{
			Language: req.Msg.Language, Limit: pseudoPerBand, MinDifficulty: band.MinDifficulty, MaxDifficulty: band.MaxDifficulty,
		})
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		for _, row := range pseudoRows {
			items = append(items, &vocabv1.ProbeItem{ItemType: vocab.ProbeItemPseudoword, Form: row.Form})
		}
	}
	if len(items) == 0 {
		return nil, connect.NewError(connect.CodeInternal, errors.New("no probe items available for this language"))
	}
	rand.Shuffle(len(items), func(i, j int) { items[i], items[j] = items[j], items[i] })

	return connect.NewResponse(&vocabv1.StartVocabProbeResponse{
		SessionId: uuid.New().String(),
		Items:     items,
	}), nil
}

// SubmitVocabProbe scores a completed probe batch: re-derives each item's
// difficulty server-side (never trusts the client's item_type/difficulty,
// only the form + known self-report), fits an ability estimate via
// irt.FitTheta on the real-word responses, and -- unless the pseudoword
// false-alarm rate is too high to trust the session -- bulk-seeds a
// graduated range of user_words with real FSRS state, one mastery_score
// per rank rather than a single flat value (see
// vocab.ComputeSeedZone/MasteryScoreForRank and SeedGraduatedKnownWords).
func (h *VocabHandler) SubmitVocabProbe(ctx context.Context, req *connect.Request[vocabv1.SubmitVocabProbeRequest]) (*connect.Response[vocabv1.SubmitVocabProbeResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	if req.Msg.Language == "" || len(req.Msg.Responses) == 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("language and responses are required"))
	}
	sessionID, err := apiutil.ParseUUID(req.Msg.SessionId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid session_id"))
	}

	knownByForm := make(map[string]bool, len(req.Msg.Responses))
	forms := make([]string, 0, len(req.Msg.Responses))
	for _, r := range req.Msg.Responses {
		knownByForm[r.Form] = r.Known
		forms = append(forms, r.Form)
	}

	// A real lemma and a generated pseudoword form can never collide (see
	// build_pseudoword_dict.py's real-lemma exclusion filter), so each
	// form matches at most one of these two lookups.
	realRows, err := h.db.GetLemmaFrequencies(ctx, db.GetLemmaFrequenciesParams{Language: req.Msg.Language, Lemmas: forms})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	pseudoRows, err := h.db.GetPseudowordDifficulties(ctx, db.GetPseudowordDifficultiesParams{Language: req.Msg.Language, Forms: forms})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	var realResponses []irt.Response
	var pseudoKnown []bool
	responseRows := make([]db.InsertVocabProbeResponsesParams, 0, len(req.Msg.Responses))

	for _, row := range realRows {
		known, ok := knownByForm[row.Lemma]
		if !ok {
			continue
		}
		difficulty := math.Log(float64(row.Rank))
		realResponses = append(realResponses, irt.Response{Difficulty: difficulty, Known: known})
		responseRows = append(responseRows, db.InsertVocabProbeResponsesParams{
			UserID: userID, Language: req.Msg.Language, ItemType: vocab.ProbeItemWord,
			LemmaOrForm: row.Lemma, Difficulty: difficulty, Known: known, SessionID: sessionID,
		})
	}
	for _, row := range pseudoRows {
		known, ok := knownByForm[row.Form]
		if !ok {
			continue
		}
		pseudoKnown = append(pseudoKnown, known)
		responseRows = append(responseRows, db.InsertVocabProbeResponsesParams{
			UserID: userID, Language: req.Msg.Language, ItemType: vocab.ProbeItemPseudoword,
			LemmaOrForm: row.Form, Difficulty: row.Difficulty, Known: known, SessionID: sessionID,
		})
	}
	if len(realResponses) == 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("no recognized real-word responses"))
	}

	theta, thetaSE, ok := irt.FitTheta(realResponses)
	if !ok {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("could not fit an ability estimate from these responses -- try a batch spanning a wider range of known/unknown words"))
	}
	falseAlarmRate := irt.FalseAlarmRate(pseudoKnown)

	if _, err := h.db.InsertVocabProbeResponses(ctx, responseRows); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if err := h.db.UpsertUserVocabAbility(ctx, db.UpsertUserVocabAbilityParams{
		UserID: userID, Language: req.Msg.Language, Theta: theta, ThetaSe: thetaSE, FalseAlarmRate: falseAlarmRate,
	}); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	var newlyKnown int32
	if falseAlarmRate <= vocab.MaxAcceptableFalseAlarmRate {
		zone := vocab.ComputeSeedZone(theta, thetaSE)
		if zone.MidpointRank > 0 {
			lemmaRows, err := h.db.GetLemmaFrequenciesUpToRank(ctx, db.GetLemmaFrequenciesUpToRankParams{
				Language: req.Msg.Language, Rank: zone.MidpointRank,
			})
			if err != nil {
				return nil, connect.NewError(connect.CodeInternal, err)
			}
			if len(lemmaRows) > 0 {
				// A blank card's first Easy-grade schedule supplies the
				// FSRS difficulty/state fields, which don't vary per word
				// here -- only mastery_score/stability/status/schedule do
				// (see vocab.MasteryScoreForRank), computed per-lemma below
				// from each word's own rank rather than one flat value for
				// the whole seeded set.
				base := review.Schedule(review.Card{}, review.GradeEasy, time.Now())
				now := time.Now()

				lemmas := make([]string, len(lemmaRows))
				statuses := make([]string, len(lemmaRows))
				masteryScores := make([]float64, len(lemmaRows))
				stabilities := make([]float64, len(lemmaRows))
				scheduledDays := make([]int32, len(lemmaRows))
				nextReviewAts := make([]pgtype.Timestamptz, len(lemmaRows))

				for i, row := range lemmaRows {
					mastery := vocab.MasteryScoreForRank(row.Rank, zone, theta)
					stabilityDays := mastery * review.MasteryTargetStabilityDays
					days := int32(math.Round(stabilityDays))

					lemmas[i] = row.Lemma
					statuses[i] = review.StatusFor(1, mastery)
					masteryScores[i] = mastery
					stabilities[i] = stabilityDays
					scheduledDays[i] = days
					nextReviewAts[i] = pgtype.Timestamptz{Time: now.AddDate(0, 0, int(days)), Valid: true}
				}

				count, err := h.db.SeedGraduatedKnownWords(ctx, db.SeedGraduatedKnownWordsParams{
					UserID:            userID,
					Language:          req.Msg.Language,
					FsrsState:         base.State,
					Difficulty:        pgtype.Float8{Float64: base.Difficulty, Valid: true},
					Reps:              1,
					Lapses:            0,
					LastReviewedAt:    pgtype.Timestamptz{Time: now, Valid: true},
					Lemmas:            lemmas,
					Statuses:          statuses,
					MasteryScores:     masteryScores,
					Stabilities:       stabilities,
					ScheduledDaysList: scheduledDays,
					NextReviewAts:     nextReviewAts,
				})
				if err != nil {
					return nil, connect.NewError(connect.CodeInternal, err)
				}
				newlyKnown = int32(count)
			}
		}
	}

	return connect.NewResponse(&vocabv1.SubmitVocabProbeResponse{
		Ability:         vocabAbilityToProto(theta, thetaSE),
		NewlyKnownWords: newlyKnown,
	}), nil
}

func (h *VocabHandler) GetVocabAbility(ctx context.Context, req *connect.Request[vocabv1.GetVocabAbilityRequest]) (*connect.Response[vocabv1.GetVocabAbilityResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	if req.Msg.Language == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("language is required"))
	}

	ability, err := h.db.GetUserVocabAbility(ctx, db.GetUserVocabAbilityParams{UserID: userID, Language: req.Msg.Language})
	if err != nil {
		return connect.NewResponse(&vocabv1.GetVocabAbilityResponse{HasEstimate: false}), nil
	}

	return connect.NewResponse(&vocabv1.GetVocabAbilityResponse{
		Ability:     vocabAbilityToProto(ability.Theta, ability.ThetaSe),
		HasEstimate: true,
	}), nil
}

func vocabAbilityToProto(theta, thetaSE float64) *vocabv1.VocabAbility {
	toRank := func(t float64) int32 {
		rank := math.Exp(t)
		if rank < 1 {
			return 1
		}
		if rank > vocab.ProbeMaxRank {
			return vocab.ProbeMaxRank
		}
		return int32(rank)
	}
	return &vocabv1.VocabAbility{
		Theta:             theta,
		ThetaSe:           thetaSE,
		EstimatedRank:     toRank(theta),
		EstimatedRankLow:  toRank(theta - vocabAbilityZScore*thetaSE),
		EstimatedRankHigh: toRank(theta + vocabAbilityZScore*thetaSE),
	}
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

func userWordToProto(row *db.UserWord, frequencyRank int32, wt wordTranslation) *vocabv1.UserWord {
	word := &vocabv1.UserWord{
		Id:              row.ID.String(),
		Language:        row.Language,
		Lemma:           row.Lemma,
		Status:          row.Status,
		CreatedAt:       row.CreatedAt.Time.Format(time.RFC3339Nano),
		FrequencyRank:   frequencyRank,
		MasteryScore:    row.MasteryScore,
		Translation:     wt.Translation,
		AltTranslations: wt.AltTranslations,
	}
	if row.NextReviewAt.Valid {
		word.NextReviewAt = row.NextReviewAt.Time.Format(time.RFC3339Nano)
	}
	return word
}

// wordTranslation is a default, sentence-free translation for a saved
// word -- see resolveWordTranslations.
type wordTranslation struct {
	Translation     string
	AltTranslations []string
}

// resolveWordTranslations batches a display translation for each word,
// preferring its most recent word_contexts row (real, previously
// sentence-resolved translation/alt_translations) and falling back to a
// bare-lemma lookup against lemma_senses for words with none at all --
// the common case for probe-seeded words, since SeedGraduatedKnownWords
// only writes user_words rows, never word_contexts (see probe.go).
//
// The fallback picks one (lemma, pos) sense group per lemma -- the first
// alphabetically by pos, per GetLemmaSenses' ORDER BY -- since there's no
// sentence to disambiguate which POS is intended; translation is that
// group's sense_rank=1 entry, alt_translations its remaining senses. This
// mirrors internal/text's lookupSenses grouping, but without any
// occurrence context: a deterministic best-effort default, not a claim
// about which sense is actually most common for the lemma overall.
func (h *VocabHandler) resolveWordTranslations(ctx context.Context, language string, words []*db.UserWord) (map[pgtype.UUID]wordTranslation, error) {
	result := make(map[pgtype.UUID]wordTranslation, len(words))
	if len(words) == 0 {
		return result, nil
	}

	ids := make([]pgtype.UUID, len(words))
	for i, w := range words {
		ids[i] = w.ID
	}
	contexts, err := h.db.GetLatestWordContexts(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, c := range contexts {
		if c.Translation != "" {
			result[c.UserWordID] = wordTranslation{Translation: c.Translation, AltTranslations: c.AltTranslations}
		}
	}

	lemmaToWordIDs := make(map[string][]pgtype.UUID)
	for _, w := range words {
		if _, ok := result[w.ID]; ok {
			continue
		}
		lemmaToWordIDs[w.Lemma] = append(lemmaToWordIDs[w.Lemma], w.ID)
	}
	if len(lemmaToWordIDs) == 0 {
		return result, nil
	}
	missingLemmas := make([]string, 0, len(lemmaToWordIDs))
	for lemma := range lemmaToWordIDs {
		missingLemmas = append(missingLemmas, lemma)
	}

	senseRows, err := h.db.GetLemmaSenses(ctx, db.GetLemmaSensesParams{Language: language, Lemmas: missingLemmas})
	if err != nil {
		return nil, err
	}
	type senseGroup struct {
		pos    string
		senses []string
	}
	groups := make(map[string]*senseGroup, len(missingLemmas))
	for _, r := range senseRows {
		g, ok := groups[r.Lemma]
		if !ok {
			g = &senseGroup{pos: r.Pos}
			groups[r.Lemma] = g
		}
		if g.pos != r.Pos {
			continue // a later (lemma, pos) group -- keep only the first
		}
		g.senses = append(g.senses, r.Translation)
	}
	for lemma, g := range groups {
		if len(g.senses) == 0 {
			continue
		}
		wt := wordTranslation{Translation: g.senses[0]}
		if len(g.senses) > 1 {
			wt.AltTranslations = g.senses[1:]
		}
		for _, id := range lemmaToWordIDs[lemma] {
			result[id] = wt
		}
	}
	return result, nil
}
