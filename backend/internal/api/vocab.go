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
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sukhmai/language-tutor/internal/analytics"
	"github.com/sukhmai/language-tutor/internal/apiutil"
	"github.com/sukhmai/language-tutor/internal/auth"
	"github.com/sukhmai/language-tutor/internal/db"
	vocabv1 "github.com/sukhmai/language-tutor/internal/gen/vocab/v1"
	"github.com/sukhmai/language-tutor/internal/gen/vocab/v1/vocabv1connect"
	"github.com/sukhmai/language-tutor/internal/jobs"
	"github.com/sukhmai/language-tutor/internal/languages"
	"github.com/sukhmai/language-tutor/internal/mastery"
	"github.com/sukhmai/language-tutor/internal/review"
	"github.com/sukhmai/language-tutor/internal/text"
	"github.com/sukhmai/language-tutor/internal/vocab"
	"github.com/sukhmai/language-tutor/internal/vocab/irt"
)

const (
	defaultReviewLimit  = 30 // candidate pool; the session composer selects ten
	defaultNewLimit     = 3
	defaultSessionSize  = 10
	dailyNewLimit       = 5
	defaultForecastDays = 90
	maxForecastDays     = 180

	distractorCount        = 3 // wrong options alongside the correct translation
	recognitionPoolLimit   = 500
	minRecognitionChance   = 0.1
	maxRecognitionChance   = 0.5
	typedRecognitionChance = 0.3
	minRecallChance        = 0.2
	maxRecallChance        = 0.6

	// vocabAbilityZScore is used to turn theta_se into the confidence
	// range shown to the user (VocabAbility.estimated_rank_low/high) -- a
	// ~95% interval, same z-score vocab.ConfidentKnownRank uses for its
	// conservative lower bound.
	vocabAbilityZScore = 1.96
)

type VocabHandler struct {
	vocabv1connect.UnimplementedVocabServiceHandler
	db         *db.Queries
	pool       *pgxpool.Pool // needed for SubmitAnswer's reschedule+log transaction
	jobsClient *asynq.Client
	analyzer   text.AnalyzerClient
	analytics  *analytics.Client
}

var _ vocabv1connect.VocabServiceHandler = (*VocabHandler)(nil)

// activeTargetLanguage resolves the gloss language for learner state in
// language: the learner's native language. A learner studying their own
// language (a native-language video filed under it) gets English glosses, or
// Spanish when the language itself is English.
func (h *VocabHandler) activeTargetLanguage(ctx context.Context, userID pgtype.UUID, language string) (string, error) {
	return glossLanguageFor(ctx, h.db, userID, language)
}

func glossLanguageFor(ctx context.Context, q *db.Queries, userID pgtype.UUID, language string) (string, error) {
	native, err := q.GetNativeLanguage(ctx, userID)
	if err != nil {
		return "", connect.NewError(connect.CodeInternal, err)
	}
	target := native
	if target == language {
		target = "en"
		if language == "en" {
			target = "es"
		}
	}
	if !languages.IsSupported(language, target) {
		return "", connect.NewError(connect.CodeInvalidArgument, errors.New("unsupported language"))
	}
	return target, nil
}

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
	// The lexeme is what gets saved. The sense is recorded alongside it as the
	// meaning this occurrence carried, and is allowed to be absent: a token
	// whose contextual sense never resolved is still an identifiable word, and
	// refusing to save it was stranding common verbs the LLM declined to
	// commit on.
	senseID := token.LexemeSenseID
	if !token.LexemeID.Valid {
		// Older analyzed texts may predate dictionary-independent lexeme
		// materialization. Create the identity now so those tokens have the
		// same save/status/unsave behavior as newly analyzed texts.
		lexemes, err := h.db.UpsertLexemes(ctx, db.UpsertLexemesParams{
			Language: text.Language,
			Lemmas:   []string{lemma},
			Poses:    []string{canonicalVocabPOS(token.Pos)},
		})
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		if len(lexemes) == 0 {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("token has no lexeme"))
		}
		token.LexemeID = lexemes[0].ID
		if err := h.db.UpdateTextTokenLexeme(ctx, db.UpdateTextTokenLexemeParams{
			LexemeID: token.LexemeID,
			TextID:   textID,
			Position: token.Position,
		}); err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
	}

	userWord, err := vocab.EnsureSavedLexeme(ctx, h.db, userID, token.LexemeID, senseID, text.TargetLanguage)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	if err := h.db.InsertWordContext(ctx, db.InsertWordContextParams{
		ID:              userWord.ID,
		TextID:          textID,
		StartOffset:     snippetStart,
		EndOffset:       snippetEnd,
		TokenPosition:   token.Position,
		Snippet:         snippet,
		Pos:             token.Pos,
		Translation:     token.Translation,
		AltTranslations: token.AltTranslations,
		LexemeSenseID:   senseID,
	}); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	// A text can have completed translation before the learner saves a word
	// from it. If that translation ran before LLM sense enrichment existed (or
	// exhausted its retries), there is no later text event to create the
	// lemma-level primary sense. Requeue the existing text only when this save
	// still has no usable primary translation; the worker is idempotent and the
	// task is best-effort so saving never depends on Redis or the LLM.
	if !usableTranslation(userWord.Translation) {
		if err := jobs.EnqueueToken(ctx, h.jobsClient, jobs.TypeTranslateText, textID.String(), token.Position, asynq.MaxRetry(6), asynq.TaskID("translate-enrich:"+textID.String()+":"+strconv.Itoa(int(token.Position)))); err != nil {
			slog.Error("vocab: failed to enqueue sense enrichment", "text_id", textID.String(), "user_word_id", userWord.ID.String(), "err", err)
		}
	}

	// Best-effort backfill: pull in a few other occurrences of this lemma
	// from the user's already-analyzed texts, so recall has more than one
	// sentence to draw from immediately rather than waiting for the lemma
	// to happen to reappear in a future text. One-shot cost at save time,
	// never blocks the save itself.
	// Sense-scoped by design (see FindOtherSenseOccurrences): pulling in other
	// occurrences is only safe when we know which meaning to match. An
	// unresolved occurrence simply starts with the one context it was saved
	// from.
	if senseID.Valid {
		h.backfillContexts(ctx, userWord.ID, userID, text.Language, senseID, textID)
	}

	// Best-effort: not every lemma is in the frequency dictionary.
	var frequencyRank int32
	if freq, err := h.db.GetLexemeFrequency(ctx, db.GetLexemeFrequencyParams{Language: text.Language, Lemma: lemma, Pos: userWord.Pos}); err == nil {
		frequencyRank = freq.Rank
	}

	translations, err := h.resolveWordTranslations(ctx, text.Language, []*db.UserWord{userWord})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	h.analytics.Capture(userID.String(), "word saved", map[string]any{
		"word_id": userWord.ID.String(), "text_id": textID.String(),
		"language": text.Language, "target_language": text.TargetLanguage,
		"source": text.Source, "part_of_speech": userWord.Pos,
	})

	return connect.NewResponse(&vocabv1.SaveWordResponse{
		Word: userWordToProto(userWord, frequencyRank, translations[userWord.ID], false, false),
	}), nil
}

// backfillContexts pulls in up to vocab.BackfillContextLimit other
// occurrences of lemma from userID's already-analyzed texts (excluding
// savedFromTextID, whose context was already inserted by the caller) so
// recall has more than one sentence to draw from right away. Best-effort:
// logs and returns on any error rather than failing the save that
// triggered it.
func (h *VocabHandler) backfillContexts(ctx context.Context, userWordID, userID pgtype.UUID, language string, senseID, savedFromTextID pgtype.UUID) {
	tokens, err := h.db.FindOtherSenseOccurrences(ctx, db.FindOtherSenseOccurrencesParams{
		UserID:        userID,
		Language:      language,
		LexemeSenseID: senseID,
		TextID:        savedFromTextID,
		Limit:         vocab.BackfillContextLimit,
	})
	if err != nil {
		slog.Error("vocab: sense backfill lookup failed", "sense_id", senseID.String(), "err", err)
		return
	}

	for _, tok := range tokens {
		srcText, err := h.db.GetText(ctx, db.GetTextParams{ID: tok.TextID, UserID: userID})
		if err != nil {
			continue
		}
		snippet, start, end := vocab.ExtractSnippetWithOffsets(srcText.Content, tok.StartOffset, tok.EndOffset)
		if err := h.db.InsertWordContext(ctx, db.InsertWordContextParams{
			ID:              userWordID,
			TextID:          tok.TextID,
			StartOffset:     start,
			EndOffset:       end,
			TokenPosition:   tok.Position,
			Snippet:         snippet,
			Pos:             tok.Pos,
			Translation:     tok.Translation,
			AltTranslations: tok.AltTranslations,
			LexemeSenseID:   tok.LexemeSenseID,
		}); err != nil {
			slog.Error("vocab: sense backfill insert failed", "sense_id", senseID.String(), "err", err)
		}
	}

	if err := h.db.TrimWordContexts(ctx, db.TrimWordContextsParams{UserWordID: userWordID, Limit: vocab.MaxContextsPerWord}); err != nil {
		slog.Error("vocab: sense backfill trim failed", "sense_id", senseID.String(), "err", err)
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

	if _, err := h.db.DeleteUserWordByLexeme(ctx, db.DeleteUserWordByLexemeParams{
		UserID: userID, LexemeID: token.LexemeID, TargetLanguage: text.TargetLanguage,
	}); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	h.analytics.Capture(userID.String(), "word removed", map[string]any{
		"text_id": textID.String(), "language": text.Language,
		"target_language": text.TargetLanguage, "source": text.Source,
	})

	return connect.NewResponse(&vocabv1.RemoveWordResponse{}), nil
}

// ResetWord returns a saved word to "new" without unsaving it. Evidence events
// are deleted along with the derived mastery rows: recompute_mastery replays
// that log, so keeping it would resurrect the progress on the next recompute.
func (h *VocabHandler) ResetWord(ctx context.Context, req *connect.Request[vocabv1.ResetWordRequest]) (*connect.Response[vocabv1.ResetWordResponse], error) {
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
	text, err := h.db.GetText(ctx, db.GetTextParams{ID: textID, UserID: userID})
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	token, err := h.db.GetTextToken(ctx, db.GetTextTokenParams{TextID: textID, Position: req.Msg.TokenPosition})
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("token not found for text_id/token_position"))
	}
	words, err := h.db.GetUserWordsByLexemeIDs(ctx, db.GetUserWordsByLexemeIDsParams{UserID: userID, LexemeIds: []pgtype.UUID{token.LexemeID}})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	var word *db.UserWord
	for _, w := range words {
		if w.TargetLanguage == text.TargetLanguage {
			word = w
			break
		}
	}
	if word == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("word is not saved"))
	}

	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	defer tx.Rollback(ctx)
	qtx := h.db.WithTx(tx)
	if err := qtx.DeleteEvidenceEventsForWord(ctx, word.ID); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if err := qtx.DeleteWordMasteryForWord(ctx, word.ID); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if err := qtx.ResetReviewCardsForWord(ctx, word.ID); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if _, err := qtx.ResetUserWordProgress(ctx, db.ResetUserWordProgressParams{ID: word.ID, UserID: userID}); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	h.analytics.Capture(userID.String(), "word reset", map[string]any{
		"text_id": textID.String(), "language": text.Language, "target_language": text.TargetLanguage,
	})
	return connect.NewResponse(&vocabv1.ResetWordResponse{}), nil
}

func (h *VocabHandler) GetSavedLexemes(ctx context.Context, req *connect.Request[vocabv1.GetSavedLexemesRequest]) (*connect.Response[vocabv1.GetSavedLexemesResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}

	if len(req.Msg.LexemeIds) == 0 {
		return connect.NewResponse(&vocabv1.GetSavedLexemesResponse{Statuses: map[string]string{}}), nil
	}

	lexemeIDs := make([]pgtype.UUID, 0, len(req.Msg.LexemeIds))
	for _, rawID := range req.Msg.LexemeIds {
		id, parseErr := apiutil.ParseUUID(rawID)
		if parseErr != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid lexeme_id"))
		}
		lexemeIDs = append(lexemeIDs, id)
	}

	rows, err := h.db.GetUserWordsByLexemeIDs(ctx, db.GetUserWordsByLexemeIDsParams{
		UserID:    userID,
		LexemeIds: lexemeIDs,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	statuses := make(map[string]string, len(rows))
	for _, row := range rows {
		statuses[row.LexemeID.String()] = row.Status
	}

	return connect.NewResponse(&vocabv1.GetSavedLexemesResponse{Statuses: statuses}), nil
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

	case vocabv1.WordSort_WORD_SORT_RECENTLY_UPDATED:
		rows, err = h.db.ListUserWordsByLastEvidence(ctx, db.ListUserWordsByLastEvidenceParams{
			UserID: userID, Language: req.Msg.Language, Search: search, Statuses: statuses,
			HasCursor: hasCursor, CursorID: cursorID, PageSize: fetchLimit,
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
	assessmentEstimateIDs, err := h.assessmentEstimateWordIDs(ctx, userID, req.Msg.Language, userWordIDs(rows))
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	importEstimateIDs, err := h.importEstimateWordIDs(ctx, userID, req.Msg.Language, userWordIDs(rows))
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	words := make([]*vocabv1.UserWord, len(rows))
	for i, row := range rows {
		var frequencyRank int32
		if freq, err := h.db.GetLexemeFrequency(ctx, db.GetLexemeFrequencyParams{Language: row.Language, Lemma: row.Lemma, Pos: row.Pos}); err == nil {
			frequencyRank = freq.Rank
		}
		words[i] = userWordToProto(row, frequencyRank, translations[row.ID], assessmentEstimateIDs[row.ID], importEstimateIDs[row.ID])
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
	historyRows, err := h.db.ListEffectiveVocabHistory(ctx, db.ListEffectiveVocabHistoryParams{UserID: userID, Language: req.Msg.Language})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	history := make([]*vocabv1.EffectiveVocabPoint, len(historyRows))
	for i, row := range historyRows {
		history[i] = &vocabv1.EffectiveVocabPoint{Date: row.Day.Time.Format("2006-01-02"), EffectiveKnownWords: row.EffectiveKnownWords}
	}

	videoSeconds, err := h.db.SumUserVideoSeconds(ctx, db.SumUserVideoSecondsParams{UserID: userID, Language: req.Msg.Language})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	practiceSeconds, err := h.db.SumUserPracticeSeconds(ctx, db.SumUserPracticeSecondsParams{UserID: userID, Language: req.Msg.Language})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	markers := vocab.CEFRMarkers(req.Msg.Language)
	cefrMarkers := make([]*vocabv1.CEFRMarker, len(markers))
	for i, m := range markers {
		cefrMarkers[i] = &vocabv1.CEFRMarker{Level: m.Level, WordCount: m.WordCount}
	}

	stats := &vocabv1.VocabStats{
		StatusCounts:          statusCounts,
		EffectiveKnownWords:   effectiveKnown,
		CefrMarkers:           cefrMarkers,
		EffectiveVocabHistory: history,
		VideoSeconds:          videoSeconds,
		PracticeSeconds:       practiceSeconds,
	}
	targetLanguage, err := h.activeTargetLanguage(ctx, userID, req.Msg.Language)
	if err != nil {
		return nil, err
	}
	probeHistory, err := h.db.GetVocabProbeHistory(ctx, db.GetVocabProbeHistoryParams{UserID: userID, Language: req.Msg.Language, TargetLanguage: targetLanguage})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	stats.ProbeCount = probeHistory.ProbeCount
	if probeHistory.LastCompletedAt.Valid {
		stats.LastProbeAt = probeHistory.LastCompletedAt.Time.Format(time.RFC3339)
	}
	if ability, err := h.db.GetUserVocabAbility(ctx, db.GetUserVocabAbilityParams{UserID: userID, Language: req.Msg.Language, TargetLanguage: targetLanguage}); err == nil {
		maxProbeRank, err := h.probeMaxRank(ctx, req.Msg.Language)
		if err != nil {
			return nil, err
		}
		stats.Ability = vocabAbilityToProto(ability.Theta, ability.ThetaSe, maxProbeRank)
		stats.HasAbility = true
	}

	return connect.NewResponse(&vocabv1.GetVocabStatsResponse{Stats: stats}), nil
}

// GetReviewForecast backs the dashboard's forward-looking workload chart.
// The database groups cards by the requested calendar timezone; this handler
// fills the zero-card days so the client can render an honest continuous axis.
func (h *VocabHandler) GetReviewForecast(ctx context.Context, req *connect.Request[vocabv1.GetReviewForecastRequest]) (*connect.Response[vocabv1.GetReviewForecastResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	if req.Msg.Language == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("language is required"))
	}

	days := int(req.Msg.Days)
	if days <= 0 {
		days = defaultForecastDays
	}
	if days > maxForecastDays {
		days = maxForecastDays
	}
	timezone := req.Msg.Timezone
	if timezone == "" {
		timezone = "UTC"
	}
	location, err := time.LoadLocation(timezone)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid timezone"))
	}

	rows, err := h.db.GetReviewForecast(ctx, db.GetReviewForecastParams{
		UserID: userID, Language: req.Msg.Language, Timezone: timezone, Days: int32(days),
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	forecastDays := make([]*vocabv1.ReviewForecastDay, days)
	byDate := make(map[string]*vocabv1.ReviewForecastDay, days)
	today := time.Now().In(location)
	for i := 0; i < days; i++ {
		date := today.AddDate(0, 0, i).Format("2006-01-02")
		day := &vocabv1.ReviewForecastDay{Date: date}
		forecastDays[i] = day
		byDate[date] = day
	}

	for _, row := range rows {
		day := byDate[row.ReviewDate]
		if day == nil {
			continue
		}
		day.TotalCards += row.CardCount
		day.Strengths = addForecastCount(day.Strengths, row.Status, row.CardCount)
		day.ReviewModes = addForecastCount(day.ReviewModes, row.NextReviewMode, row.CardCount)
	}

	return connect.NewResponse(&vocabv1.GetReviewForecastResponse{
		Days: forecastDays, Timezone: timezone,
	}), nil
}

func addForecastCount(counts []*vocabv1.ReviewForecastCount, key string, count int32) []*vocabv1.ReviewForecastCount {
	for _, item := range counts {
		if item.Key == key {
			item.Count += count
			return counts
		}
	}
	return append(counts, &vocabv1.ReviewForecastCount{Key: key, Count: count})
}

// wordDetailContextLimit and wordDetailHistoryLimit cap what one word page
// carries. The page shows three contexts behind a "show more" and a short
// review log, so these are generous rather than tight -- but a word met in
// fifty places should not ship fifty sentences to render a meta line.
const (
	wordDetailContextLimit = 10
	wordDetailHistoryLimit = 20
)

// GetWordDetail backs /vocab/[id]: the word itself, where it was met, and
// how its mastery has moved. Everything here was already stored -- contexts in
// word_contexts, reviews in evidence_events -- but nothing read it back, so a
// saved word could only ever be seen as its current tier.
func (h *VocabHandler) GetWordDetail(ctx context.Context, req *connect.Request[vocabv1.GetWordDetailRequest]) (*connect.Response[vocabv1.GetWordDetailResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	if req.Msg.Language == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("language is required"))
	}
	if req.Msg.UserWordId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("user_word_id is required"))
	}

	var wordID pgtype.UUID
	if scanErr := wordID.Scan(req.Msg.UserWordId); scanErr != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid user_word_id"))
	}
	row, err := h.db.GetUserWord(ctx, db.GetUserWordParams{ID: wordID, UserID: userID})
	if err != nil {
		// Both queries are ownership-scoped, so "not yours" and "doesn't
		// exist" are the same no-rows error -- and must stay indistinguishable
		// from the outside, or this becomes a probe for other users' vocabulary.
		return nil, connect.NewError(connect.CodeNotFound, errors.New("word not found"))
	}
	if row.Language != req.Msg.Language {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("word not found"))
	}

	contextRows, err := h.db.ListWordContextsForWord(ctx, db.ListWordContextsForWordParams{
		UserWordID: row.ID, RowLimit: wordDetailContextLimit,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	contextCount, err := h.db.CountWordContexts(ctx, row.ID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	// One batched title lookup for the distinct texts behind this page of
	// contexts, rather than a query per context.
	titles := map[pgtype.UUID]string{}
	threadIDs := map[pgtype.UUID]string{}
	if len(contextRows) > 0 {
		seen := make(map[pgtype.UUID]struct{}, len(contextRows))
		textIDs := make([]pgtype.UUID, 0, len(contextRows))
		for _, c := range contextRows {
			if _, ok := seen[c.TextID]; ok {
				continue
			}
			seen[c.TextID] = struct{}{}
			textIDs = append(textIDs, c.TextID)
		}
		sources, err := h.db.GetTextTitlesByIDs(ctx, db.GetTextTitlesByIDsParams{TextIds: textIDs, UserID: userID})
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		for _, src := range sources {
			title := src.Title
			if title == "" {
				title = src.Preview
			}
			titles[src.ID] = title
			threadIDs[src.ID] = src.ThreadID.String()
		}
	}

	contexts := make([]*vocabv1.WordContextRef, len(contextRows))
	for i, c := range contextRows {
		contexts[i] = &vocabv1.WordContextRef{
			Id:              c.ID.String(),
			TextId:          c.TextID.String(),
			TextTitle:       titles[c.TextID],
			ThreadId:        threadIDs[c.TextID],
			Sentence:        c.Snippet,
			OccurrenceStart: c.StartOffset,
			OccurrenceEnd:   c.EndOffset,
			TokenPosition:   c.TokenPosition,
			SeenAt:          c.CreatedAt.Time.Format(time.RFC3339Nano),
			LexemeSenseId:   uuidString(c.LexemeSenseID),
		}
	}

	eventRows, err := h.db.ListReviewEventsForWord(ctx, db.ListReviewEventsForWordParams{
		UserWordID: row.ID, RowLimit: wordDetailHistoryLimit,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	counts, err := h.db.CountReviewEventsForWord(ctx, row.ID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	history := make([]*vocabv1.ReviewEvent, len(eventRows))
	for i, e := range eventRows {
		history[i] = evidenceEventToProto(e)
	}

	var frequencyRank int32
	if freq, err := h.db.GetLexemeFrequency(ctx, db.GetLexemeFrequencyParams{Language: row.Language, Lemma: row.Lemma, Pos: row.Pos}); err == nil {
		frequencyRank = freq.Rank
	}
	translations, err := h.resolveWordTranslations(ctx, req.Msg.Language, []*db.UserWord{row})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	assessmentEstimateIDs, err := h.assessmentEstimateWordIDs(ctx, userID, req.Msg.Language, []pgtype.UUID{row.ID})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	importEstimateIDs, err := h.importEstimateWordIDs(ctx, userID, req.Msg.Language, []pgtype.UUID{row.ID})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	tiers := make([]*vocabv1.MasteryTier, len(review.MasteryTiers))
	for i, t := range review.MasteryTiers {
		tiers[i] = &vocabv1.MasteryTier{Name: t.Name, Min: t.Min}
	}

	// The word's full meaning range, with the ones this learner has actually
	// met marked by a non-zero context count. Senses are attributes of the
	// word, not separate vocabulary items, so they are read here rather than
	// being rows the learner has to collect.
	senseRows, err := h.db.ListLexemeSensesForWord(ctx, db.ListLexemeSensesForWordParams{
		ID: row.ID, UserID: userID,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	senses := make([]*vocabv1.WordSense, len(senseRows))
	for i, sr := range senseRows {
		senses[i] = &vocabv1.WordSense{
			LexemeSenseId: sr.LexemeSenseID.String(),
			SenseRank:     sr.SenseRank,
			Translation:   sr.Translation,
			ContextCount:  int32(sr.ContextCount),
			Source:        sr.Source,
			Status:        sr.Status,
		}
	}

	return connect.NewResponse(&vocabv1.GetWordDetailResponse{
		Word:         userWordToProto(row, frequencyRank, translations[row.ID], assessmentEstimateIDs[row.ID], importEstimateIDs[row.ID]),
		Contexts:     contexts,
		History:      history,
		ContextCount: contextCount,
		ReviewCount:  counts.ReviewCount,
		CorrectCount: counts.CorrectCount,
		Tiers:        tiers,
		Senses:       senses,
	}), nil
}

func evidenceEventToProto(e *db.EvidenceEvent) *vocabv1.ReviewEvent {
	return &vocabv1.ReviewEvent{
		ReviewedAt:      e.CreatedAt.Time.Format(time.RFC3339Nano),
		Mode:            reviewModeForSkill(e.Skill),
		Correct:         e.Outcome >= 1.0,
		MasteryAfter:    e.MasteryAfter.Float64,
		HasMasteryAfter: e.MasteryAfter.Valid,
		Skill:           e.Skill,
		Source:          e.Source,
		Outcome:         e.Outcome,
	}
}

// skillForReviewMode and reviewModeForSkill are deliberately adjacent: the
// mapping is written on the way in (SubmitAnswer, which records the skill on
// the evidence_events row) and retained on the way out for older clients that
// only understand ReviewMode. Splitting them across the file is how the two
// halves drift.
//
// Free composition is the only production evidence. Typing a lemma from its
// translation is cued recall even though its UI mode remains distinct.
func skillForReviewMode(mode vocabv1.ReviewMode) string {
	switch mode {
	case vocabv1.ReviewMode_REVIEW_MODE_RECOGNITION:
		return mastery.SkillMeaningRecognition
	default:
		return mastery.SkillCuedRecall
	}
}

func reviewModeForSkill(skill string) vocabv1.ReviewMode {
	switch skill {
	case mastery.SkillMeaningRecognition:
		return vocabv1.ReviewMode_REVIEW_MODE_RECOGNITION
	case mastery.SkillProduction:
		return vocabv1.ReviewMode_REVIEW_MODE_PRODUCTION
	case mastery.SkillLegacyTypedRecognition:
		return vocabv1.ReviewMode_REVIEW_MODE_TYPED_RECOGNITION
	case mastery.SkillCuedRecall:
		return vocabv1.ReviewMode_REVIEW_MODE_RECALL
	default:
		return vocabv1.ReviewMode_REVIEW_MODE_UNSPECIFIED
	}
}

// toSkillStates adapts persisted word_mastery rows to the mastery package's
// weighted-composite input.
func toSkillStates(rows []*db.WordMastery) []mastery.SkillState {
	states := make([]mastery.SkillState, len(rows))
	for i, row := range rows {
		states[i] = mastery.SkillState{
			Skill: row.Skill,
			State: mastery.State{
				ProvisionalProbability: row.ProvisionalProbability,
				ProvisionalStrength:    row.ProvisionalStrength,
				VerifiedPositive:       row.VerifiedPositiveWeight,
				VerifiedNegative:       row.VerifiedNegativeWeight,
			},
		}
	}
	return states
}

func (h *VocabHandler) ListDueWords(ctx context.Context, req *connect.Request[vocabv1.ListDueWordsRequest]) (*connect.Response[vocabv1.ListDueWordsResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	if req.Msg.Language == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("language is required"))
	}
	if active, ok, err := h.activePracticeSession(ctx, userID, req.Msg.Language); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	} else if ok {
		return connect.NewResponse(active), nil
	}

	// Legacy access is resume-only while existing sessions drain. New practice
	// starts from excerpts through PracticeService.
	return connect.NewResponse(&vocabv1.ListDueWordsResponse{}), nil
}

// computePracticePlan runs the full candidate pull + session composer without
// persisting anything. ListDueWords wraps it with persistence; the practice
// hub's PreviewPracticeSession uses it read-only so merely landing on the page
// never mints a roster. A zero practicePlan (nil cards) means nothing is due.
func (h *VocabHandler) computePracticePlan(ctx context.Context, userID pgtype.UUID, language string, reqReviewLimit, reqNewLimit int32, omitContext bool) (practicePlan, map[string]*db.ReviewCard, map[pgtype.UUID]*db.WordContext, error) {
	reviewLimit := reqReviewLimit
	if reviewLimit <= 0 {
		reviewLimit = defaultReviewLimit
	}
	newLimit := reqNewLimit
	if newLimit <= 0 {
		newLimit = defaultNewLimit
	}
	newToday, err := h.db.CountNewPracticeItemsToday(ctx, db.CountNewPracticeItemsTodayParams{UserID: userID, Language: language})
	if err != nil {
		return practicePlan{}, nil, nil, err
	}
	if remaining := dailyNewLimit - newToday; remaining < newLimit {
		newLimit = remaining
	}
	if newLimit < 0 {
		newLimit = 0
	}

	dueCards, err := h.db.GetDueReviewCards(ctx, db.GetDueReviewCardsParams{UserID: userID, Language: language, Limit: reviewLimit})
	if err != nil {
		return practicePlan{}, nil, nil, err
	}
	var newCards []*db.ReviewCard
	if newLimit > 0 {
		newCards, err = h.db.GetNewReviewCards(ctx, db.GetNewReviewCardsParams{UserID: userID, Language: language, Limit: newLimit})
		if err != nil {
			return practicePlan{}, nil, nil, err
		}
	}

	// Candidate order remains due-before-new and urgency-ordered. The session
	// composer below supplies variety without discarding that priority signal.
	cardRows := append(dueCards, newCards...)
	if len(cardRows) == 0 {
		return practicePlan{}, nil, nil, nil
	}

	wordIDs := make([]pgtype.UUID, len(cardRows))
	for i, card := range cardRows {
		wordIDs[i] = card.UserWordID
	}
	wordRows, err := h.db.GetUserWordsByIDs(ctx, db.GetUserWordsByIDsParams{UserID: userID, Ids: wordIDs})
	if err != nil {
		return practicePlan{}, nil, nil, err
	}
	wordByID := make(map[pgtype.UUID]*db.UserWord, len(wordRows))
	for _, row := range wordRows {
		wordByID[row.ID] = row
	}
	assessmentEstimateIDs, err := h.assessmentEstimateWordIDs(ctx, userID, language, wordIDs)
	if err != nil {
		return practicePlan{}, nil, nil, err
	}
	importEstimateIDs, err := h.importEstimateWordIDs(ctx, userID, language, wordIDs)
	if err != nil {
		return practicePlan{}, nil, nil, err
	}
	// Random, not latest -- recall should draw from every place the word
	// has appeared, not always the same sentence.
	contexts, err := h.db.GetRandomWordContexts(ctx, wordIDs)
	if err != nil {
		return practicePlan{}, nil, nil, err
	}
	contextByWord := make(map[pgtype.UUID]*db.WordContext, len(contexts))
	for _, c := range contexts {
		contextByWord[c.UserWordID] = c
	}
	translations, err := h.resolveWordTranslations(ctx, language, wordRows)
	if err != nil {
		return practicePlan{}, nil, nil, err
	}
	promptTranslations, err := h.resolvePromptTranslations(ctx, language, wordRows, contextByWord)
	if err != nil {
		return practicePlan{}, nil, nil, err
	}

	dictionaryCandidates, err := h.db.GetRecognitionCandidates(ctx, db.GetRecognitionCandidatesParams{
		Language: language,
		Limit:    recognitionPoolLimit,
	})
	if err != nil {
		return practicePlan{}, nil, nil, err
	}

	// One pass to resolve frequency ranks and build the distractor pool.
	// Recognition-mode cards draw wrong options from the current batch plus a
	// dictionary-backed pool, so a small due/new batch can still use meaning
	// recognition.
	frequencyRanks := make(map[pgtype.UUID]int32, len(cardRows))
	pool := make([]vocab.DistractorCandidate, 0, len(cardRows)+len(dictionaryCandidates))
	for _, candidate := range dictionaryCandidates {
		pool = append(pool, vocab.DistractorCandidate{
			Lemma: candidate.Lemma, Translation: candidate.Translation,
			FrequencyRank: candidate.FrequencyRank, Pos: candidate.Pos,
		})
	}
	for _, reviewCard := range cardRows {
		row, ok := wordByID[reviewCard.UserWordID]
		if !ok {
			continue
		}
		var rank int32
		if freq, err := h.db.GetLexemeFrequency(ctx, db.GetLexemeFrequencyParams{Language: row.Language, Lemma: row.Lemma, Pos: row.Pos}); err == nil {
			rank = freq.Rank
		}
		frequencyRanks[row.ID] = rank
		promptTranslation := promptTranslations[row.ID]
		if usableTranslation(promptTranslation) {
			pos := ""
			if wc, ok := contextByWord[row.ID]; ok {
				pos = wc.Pos
			}
			pool = append(pool, vocab.DistractorCandidate{
				Lemma: row.Lemma, Translation: promptTranslation, FrequencyRank: rank, Pos: pos,
			})
		}
	}

	cards := make([]*vocabv1.ReviewCard, 0, len(cardRows))
	rowsByID := make(map[string]*db.ReviewCard, len(cardRows))
	for _, row := range cardRows {
		rowsByID[row.ID.String()] = row
	}
	// Collected during the loop rather than re-derived after it: a card's
	// mode can still fall back to recall partway through, so which cards
	// need a passage isn't known until each one has settled.
	recallContexts := make(map[*vocabv1.ReviewCard]*db.WordContext, len(cardRows))
	for _, reviewCard := range cardRows {
		row, ok := wordByID[reviewCard.UserWordID]
		if !ok {
			continue
		}
		wc, hasContext := contextByWord[row.ID]
		promptTranslation := promptTranslations[row.ID]

		card := &vocabv1.ReviewCard{
			Id: reviewCard.ID.String(),
			// The saved word's primary sense is the generic prompt for every
			// practice mode. The selected context sense remains available on
			// the recall context and must not replace this with an inflected or
			// idiomatic sentence translation.
			Word: userWordToProto(row, frequencyRanks[row.ID], translations[row.ID], assessmentEstimateIDs[row.ID], importEstimateIDs[row.ID]),
			Mode: nextReviewModeForCard(reviewCard),
		}
		if hasContext {
			card.WordContextId = wc.ID.String()
		}

		if card.Mode == vocabv1.ReviewMode_REVIEW_MODE_RECOGNITION && usableTranslation(promptTranslation) {
			pos := ""
			if hasContext {
				pos = wc.Pos
			}
			target := vocab.DistractorCandidate{
				Lemma: row.Lemma, Translation: promptTranslation, FrequencyRank: frequencyRanks[row.ID], Pos: pos,
			}
			if options, ok := vocab.BuildOptions(pool, target, distractorCount); ok {
				card.Mode = vocabv1.ReviewMode_REVIEW_MODE_RECOGNITION
				card.Options = options
				card.PromptTranslation = promptTranslation
			} else if hasContext {
				card.Mode = vocabv1.ReviewMode_REVIEW_MODE_RECALL
			} else {
				// Inferred probe words have no sentence to fall back to. If the
				// dictionary pool cannot produce recognition distractors, leave
				// this card queued rather than returning an unanswerable prompt.
				continue
			}
		} else if card.Mode == vocabv1.ReviewMode_REVIEW_MODE_TYPED_RECOGNITION {
			if usableTranslation(promptTranslation) {
				card.PromptTranslation = promptTranslation
			} else {
				if hasContext {
					// A typed-recognition prompt without a translation cannot be
					// answered. A sentence context still gives us a safe fallback.
					card.Mode = vocabv1.ReviewMode_REVIEW_MODE_RECALL
				} else {
					continue
				}
			}
		} else if card.Mode == vocabv1.ReviewMode_REVIEW_MODE_RECOGNITION {
			if hasContext {
				// A missing translation is not a valid recognition prompt. This
				// is a defensive fallback for old/degraded rows.
				card.Mode = vocabv1.ReviewMode_REVIEW_MODE_RECALL
			} else {
				continue
			}
		}

		if card.Mode == vocabv1.ReviewMode_REVIEW_MODE_RECALL {
			if !hasContext {
				// Cards scheduled before the context-aware scheduler can still
				// be due as recall with no sentence. Keep an otherwise answerable
				// card in the session by using its canonical definition instead.
				if !usableTranslation(promptTranslation) {
					continue
				}
				card.Mode = vocabv1.ReviewMode_REVIEW_MODE_TYPED_RECOGNITION
				card.PromptTranslation = promptTranslation
			} else {
				before, after := splitSnippet(wc.Snippet, wc.StartOffset, wc.EndOffset)
				card.SnippetBefore = before
				card.SnippetAfter = after
				recallContexts[card] = wc
			}
		}

		// Mirrors the expected answer SubmitAnswer grades against, per mode,
		// so the client can grade instantly (see ReviewCard.answer).
		switch card.Mode {
		case vocabv1.ReviewMode_REVIEW_MODE_RECALL:
			card.Answer, _ = recallAnswer(wc)
		case vocabv1.ReviewMode_REVIEW_MODE_RECOGNITION:
			card.Answer = card.PromptTranslation
		case vocabv1.ReviewMode_REVIEW_MODE_TYPED_RECOGNITION:
			card.Answer = row.Lemma
		}

		cards = append(cards, card)
	}

	if !omitContext && len(recallContexts) > 0 {
		if err := h.attachReviewContexts(ctx, userID, recallContexts); err != nil {
			return practicePlan{}, nil, nil, err
		}
	}
	if len(cards) == 0 {
		return practicePlan{}, nil, nil, nil
	}

	plan := composePracticeSession(cards, rowsByID, contextByWord, defaultSessionSize-1)
	plan = addProductionChallenge(plan, rowsByID, contextByWord)
	if plan.productionSourceSentence == "" {
		// No suitable previously encountered content word: spend the reserved
		// slot on another scheduled review rather than shipping a weak prompt.
		plan = composePracticeSession(cards, rowsByID, contextByWord, defaultSessionSize)
	}
	return plan, rowsByID, contextByWord, nil
}

// GetDueCount returns the active set's remaining size or the size of the next
// bounded set. The complete due pool remains an internal ranking input rather
// than becoming a learner-facing debt counter.
func (h *VocabHandler) GetDueCount(ctx context.Context, req *connect.Request[vocabv1.GetDueCountRequest]) (*connect.Response[vocabv1.GetDueCountResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}

	if req.Msg.Language == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("language is required"))
	}
	if active, ok, err := h.activePracticeSession(ctx, userID, req.Msg.Language); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	} else if ok {
		var remaining int32
		for _, card := range active.Cards {
			if !card.Completed {
				remaining++
			}
		}
		return connect.NewResponse(&vocabv1.GetDueCountResponse{Count: remaining}), nil
	}

	due, err := h.db.GetDueReviewCards(ctx, db.GetDueReviewCardsParams{
		UserID: userID, Language: req.Msg.Language, Limit: defaultSessionSize,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	count := int32(len(due))
	if count < defaultSessionSize {
		newToday, err := h.db.CountNewPracticeItemsToday(ctx, db.CountNewPracticeItemsTodayParams{
			UserID: userID, Language: req.Msg.Language,
		})
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		newLimit := min(defaultNewLimit, dailyNewLimit-newToday, defaultSessionSize-count)
		if newLimit > 0 {
			newCards, err := h.db.GetNewReviewCards(ctx, db.GetNewReviewCardsParams{
				UserID: userID, Language: req.Msg.Language, Limit: newLimit,
			})
			if err != nil {
				return nil, connect.NewError(connect.CodeInternal, err)
			}
			count += int32(len(newCards))
		}
	}
	return connect.NewResponse(&vocabv1.GetDueCountResponse{Count: count}), nil
}

// Widening the target sentence out to the passage the design shows: one
// sentence of run-up, up to two of run-out, capped so a long transcript
// sentence can't push the stage off-screen.
const (
	passageSentencesBefore = 1
	passageSentencesAfter  = 2
	passageMaxRunes        = 450
)

// attachReviewContexts fills in ReviewCard.context for recall cards, in two
// batched queries regardless of page size. Everything it adds is derived
// from text the learner has already read; the target's own surface form is
// used only to keep it *out* of the passage (see vocab.ExtractPassage), and
// is never returned -- the answer stays absent from the response, same as
// snippet_before/snippet_after.
//
// A card whose context can't be assembled (unanalyzed text, a token row that
// no longer matches) simply ships without one and the client falls back to
// the sentence alone, so an enrichment miss never costs the learner a card.
func (h *VocabHandler) attachReviewContexts(ctx context.Context, userID pgtype.UUID, byCard map[*vocabv1.ReviewCard]*db.WordContext) error {
	contextIDs := make([]pgtype.UUID, 0, len(byCard))
	contextByID := make(map[pgtype.UUID]*db.WordContext, len(byCard))
	textIDSet := make(map[pgtype.UUID]struct{}, len(byCard))
	for _, wc := range byCard {
		contextIDs = append(contextIDs, wc.ID)
		contextByID[wc.ID] = wc
		textIDSet[wc.TextID] = struct{}{}
	}
	textIDs := make([]pgtype.UUID, 0, len(textIDSet))
	for id := range textIDSet {
		textIDs = append(textIDs, id)
	}

	tokenRows, err := h.db.GetReviewContextTokens(ctx, contextIDs)
	if err != nil {
		return err
	}
	tokenByContext := make(map[pgtype.UUID]*db.TextToken, len(tokenRows))
	for _, row := range tokenRows {
		token := row.TextToken
		// word_contexts preserves the target sentence, while text_tokens is
		// replaceable whenever a text is analyzed again. A position can therefore
		// become stale even though the saved snippet remains correct. Never use a
		// live token to construct a review passage unless it still identifies the
		// target captured by that context; an absent passage safely falls back to
		// the saved sentence on the client.
		if wc, ok := contextByID[row.WordContextID]; ok && wordContextMatchesToken(wc, &token) {
			tokenByContext[row.WordContextID] = &token
		}
	}

	sourceRows, err := h.db.GetPassageSourcesByIDs(ctx, db.GetPassageSourcesByIDsParams{TextIds: textIDs, UserID: userID})
	if err != nil {
		return err
	}
	sourceByText := make(map[pgtype.UUID]*db.GetPassageSourcesByIDsRow, len(sourceRows))
	for _, row := range sourceRows {
		sourceByText[row.ID] = row
	}
	allTokens, err := h.db.GetTextTokensForTexts(ctx, textIDs)
	if err != nil {
		return err
	}
	tokensByText := make(map[pgtype.UUID][]*db.TextToken, len(textIDs))
	for _, textToken := range allTokens {
		tokensByText[textToken.TextID] = append(tokensByText[textToken.TextID], textToken)
	}

	for card, wc := range byCard {
		token, ok := tokenByContext[wc.ID]
		if !ok {
			continue
		}
		source, ok := sourceByText[wc.TextID]
		if !ok {
			continue
		}

		sentStart, sentEnd := vocab.SentenceBounds(source.Content, token.StartOffset, token.EndOffset)
		leadIn, leadOut, passageStart, passageEnd := vocab.ExtractPassage(source.Content, sentStart, sentEnd, vocab.PassageOptions{
			SentencesBefore: passageSentencesBefore,
			SentencesAfter:  passageSentencesAfter,
			MaxRunes:        passageMaxRunes,
			Answer:          token.Surface,
		})
		audioStart, audioEnd := tokenRangeForOffsets(tokensByText[wc.TextID], passageStart, passageEnd, wc.TokenPosition)

		card.Context = &vocabv1.ReviewContext{
			TextId:          wc.TextID.String(),
			Title:           passageTitle(source),
			TokenPosition:   wc.TokenPosition,
			SavedAt:         wc.CreatedAt.Time.Format(time.RFC3339Nano),
			LeadIn:          leadIn,
			LeadOut:         leadOut,
			PassageStart:    passageStart,
			PassageEnd:      passageEnd,
			Pos:             token.Pos,
			Tense:           token.Tense,
			Mood:            token.Mood,
			Person:          token.Person,
			Number:          token.Number,
			AudioStartToken: audioStart,
			AudioEndToken:   audioEnd,
		}
	}

	return nil
}

func tokenRangeForOffsets(tokens []*db.TextToken, start, end, fallback int32) (int32, int32) {
	first, last := int32(-1), int32(-1)
	for _, token := range tokens {
		if token.StartOffset < start || token.EndOffset > end {
			continue
		}
		if first < 0 {
			first = token.Position
		}
		last = token.Position
	}
	if first < 0 {
		return fallback, fallback
	}
	return first, last
}

// wordContextMatchesToken verifies that a replaceable text token still points
// to the exact surface captured in a durable review context. token_position is
// only an ordinal, so it is insufficient on its own after a re-analysis.
func wordContextMatchesToken(wc *db.WordContext, token *db.TextToken) bool {
	if wc == nil || token == nil {
		return false
	}
	runes := []rune(wc.Snippet)
	if wc.StartOffset < 0 || wc.EndOffset < wc.StartOffset || int(wc.EndOffset) > len(runes) {
		return false
	}
	if token.Surface != string(runes[wc.StartOffset:wc.EndOffset]) {
		return false
	}
	// Legacy tokens can lack a lexeme id; surface equality is the compatible
	// fallback for them. When both ids are present, require identity as well.
	return !wc.LexemeID.Valid || !token.LexemeID.Valid || wc.LexemeID == token.LexemeID
}

// passageTitle names the source text on the practice screen, falling back to
// a one-line preview of the content the way the thread sidebar does.
func passageTitle(source *db.GetPassageSourcesByIDsRow) string {
	if title := strings.TrimSpace(source.Title); title != "" {
		return title
	}
	preview := strings.Join(strings.Fields(source.Content), " ")
	if runes := []rune(preview); len(runes) > passageTitlePreviewRunes {
		return string(runes[:passageTitlePreviewRunes]) + "\u2026"
	}
	return preview
}

const passageTitlePreviewRunes = 60

// reviewModeProbabilities linearly shifts the next-review mix from recognition
// toward sentence recall as mastery grows. Typed recognition stays as a
// consistent production bridge between the two. New words bypass this mix and
// begin with MCQ recognition (the database default).
func reviewModeProbabilities(masteryScore float64) (recognition, typedRecognition, recall float64) {
	if masteryScore <= 0 {
		return maxRecognitionChance, typedRecognitionChance, minRecallChance
	}
	if masteryScore >= 1 {
		return minRecognitionChance, typedRecognitionChance, maxRecallChance
	}
	return maxRecognitionChance - (maxRecognitionChance-minRecognitionChance)*masteryScore,
		typedRecognitionChance,
		minRecallChance + (maxRecallChance-minRecallChance)*masteryScore
}

func nextReviewModeForWord(row *db.UserWord) vocabv1.ReviewMode {
	switch row.NextReviewMode {
	case "recognition":
		return vocabv1.ReviewMode_REVIEW_MODE_RECOGNITION
	case "typed_recognition":
		return vocabv1.ReviewMode_REVIEW_MODE_TYPED_RECOGNITION
	case "recall":
		return vocabv1.ReviewMode_REVIEW_MODE_RECALL
	}
	return vocabv1.ReviewMode_REVIEW_MODE_RECALL
}

func nextReviewModeForCard(card *db.ReviewCard) vocabv1.ReviewMode {
	switch card.NextReviewMode {
	case "recognition":
		return vocabv1.ReviewMode_REVIEW_MODE_RECOGNITION
	case "typed_recognition":
		return vocabv1.ReviewMode_REVIEW_MODE_TYPED_RECOGNITION
	case "recall":
		return vocabv1.ReviewMode_REVIEW_MODE_RECALL
	}
	return vocabv1.ReviewMode_REVIEW_MODE_RECALL
}

func chooseNextReviewMode(masteryScore float64, hasContext bool) string {
	recognition, typedRecognition, _ := reviewModeProbabilities(masteryScore)
	roll := rand.Float64()
	if !hasContext {
		// A probe-seeded word can have a definition before the learner has
		// encountered it in a text. Keep it reviewable with its definition,
		// but never schedule a sentence-recall prompt we cannot render.
		recognitionShare := recognition / (recognition + typedRecognition)
		if roll < recognitionShare {
			return "recognition"
		}
		return "typed_recognition"
	}
	if roll < recognition {
		return "recognition"
	}
	if roll < recognition+typedRecognition {
		return "typed_recognition"
	}
	return "recall"
}

func usableTranslation(translation string) bool {
	trimmed := strings.TrimSpace(translation)
	return trimmed != "" && trimmed != "…"
}

func compareDictionaryAlternative(answer, prompt string, candidates []*db.GetCanonicalDictionarySensesForLemmaRow) (review.CheckResult, bool) {
	for _, candidate := range candidates {
		if !review.StrongGlossOverlap(prompt, candidate.Translation) {
			continue
		}
		result := review.Compare(answer, candidate.Lemma)
		if result != review.Incorrect {
			return result, true
		}
	}
	return review.Incorrect, false
}

func (h *VocabHandler) SubmitAnswer(ctx context.Context, req *connect.Request[vocabv1.SubmitAnswerRequest]) (*connect.Response[vocabv1.SubmitAnswerResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}

	if req.Msg.ReviewCardId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("review_card_id is required"))
	}
	reviewCardID, err := apiutil.ParseUUID(req.Msg.ReviewCardId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid review_card_id"))
	}
	practiceSessionItemID, err := parseOptionalUUID(req.Msg.PracticeSessionItemId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid practice_session_item_id"))
	}
	if req.Msg.Mode == vocabv1.ReviewMode_REVIEW_MODE_PRODUCTION {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("production answers use SubmitProduction"))
	}

	// Ownership check doubles as existence check for the scheduled card.
	reviewCard, err := h.db.GetReviewCard(ctx, db.GetReviewCardParams{ID: reviewCardID, UserID: userID})
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	userWordID := reviewCard.UserWordID
	if req.Msg.UserWordId != "" {
		requestedWordID, parseErr := apiutil.ParseUUID(req.Msg.UserWordId)
		if parseErr != nil || requestedWordID != userWordID {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("review_card_id and user_word_id do not match"))
		}
	}

	var wordContext *db.WordContext
	if req.Msg.WordContextId != "" {
		wordContextID, parseErr := apiutil.ParseUUID(req.Msg.WordContextId)
		if parseErr != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid word_context_id"))
		}

		// Grade against the exact context the card was built from, not
		// "latest"/"random" fetched again -- ListDueWords draws a random
		// context per card, so an independent re-fetch here could silently
		// disagree with what the client was actually shown.
		wordContext, err = h.db.GetWordContextByID(ctx, db.GetWordContextByIDParams{ID: wordContextID, UserWordID: userWordID})
		if err != nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("word context not found"))
		}
	}

	var (
		result        review.CheckResult
		grade         review.Grade
		correctAnswer string
		answerMatch   string
		accentSlip    bool
	)

	switch req.Msg.Mode {
	case vocabv1.ReviewMode_REVIEW_MODE_RECOGNITION:
		userWord, lookupErr := h.db.GetUserWord(ctx, db.GetUserWordParams{ID: userWordID, UserID: userID})
		if lookupErr != nil {
			return nil, connect.NewError(connect.CodeNotFound, lookupErr)
		}
		contexts := map[pgtype.UUID]*db.WordContext{}
		if wordContext != nil {
			contexts[userWord.ID] = wordContext
		}
		promptTranslations, lookupErr := h.resolvePromptTranslations(ctx, userWord.Language, []*db.UserWord{userWord}, contexts)
		if lookupErr != nil {
			return nil, connect.NewError(connect.CodeInternal, lookupErr)
		}
		translation := promptTranslations[userWord.ID]
		if !usableTranslation(translation) {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("recognition card has no translation"))
		}
		correctAnswer = translation
		if review.MatchesTranslation(req.Msg.Answer, translation, nil) {
			result = review.Exact
			grade = review.GradeHard // weaker evidence than recall -- smaller stability gain
		} else {
			result = review.Incorrect
			grade = review.GradeAgain
		}

	case vocabv1.ReviewMode_REVIEW_MODE_TYPED_RECOGNITION:
		userWord, lookupErr := h.db.GetUserWord(ctx, db.GetUserWordParams{ID: userWordID, UserID: userID})
		if lookupErr != nil {
			return nil, connect.NewError(connect.CodeNotFound, lookupErr)
		}
		correctAnswer = userWord.Lemma
		result = review.Compare(req.Msg.Answer, correctAnswer)
		answerMatch = "none"
		if result != review.Incorrect {
			answerMatch = "canonical"
		} else if strings.TrimSpace(req.Msg.Answer) != "" {
			// The prompt asks for one saved lemma, but dictionary definitions are
			// not necessarily one-to-one. On a canonical miss, cheaply validate
			// the entered lemma against canonical same-POS senses rather than
			// paying for a semantic grader or accepting arbitrary fuzzy matches.
			candidateSenses, lookupErr := h.db.GetCanonicalDictionarySensesForLemma(ctx, db.GetCanonicalDictionarySensesForLemmaParams{
				Language: userWord.Language,
				Lemma:    req.Msg.Answer,
				Pos:      userWord.Pos,
			})
			if lookupErr != nil {
				return nil, connect.NewError(connect.CodeInternal, lookupErr)
			}
			if candidateResult, matched := compareDictionaryAlternative(req.Msg.Answer, userWord.Translation, candidateSenses); matched {
				result = candidateResult
				answerMatch = "dictionary_alternative"
			}
		}

		// Typed recognition gets the same one-attempt retry as sentence recall:
		// accent, case, and adjacent-transposition differences are close rather
		// than silently accepted, while the first close attempt is non-terminal.
		accentSlip = result == review.Close && review.AccentSlip(req.Msg.Answer, correctAnswer)
		if result == review.Close && !req.Msg.IsRetry && !accentSlip {
			return connect.NewResponse(&vocabv1.SubmitAnswerResponse{
				Result: checkResultToProto(result),
			}), nil
		}

		grade = review.GradeAgain
		switch {
		case result == review.Exact:
			grade = review.GradeGood
		case accentSlip:
			grade = review.GradeHard
		}

	default: // REVIEW_MODE_RECALL
		if wordContext == nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("word_context_id is required for recall"))
		}
		var ok bool
		correctAnswer, ok = recallAnswer(wordContext)
		if !ok {
			return nil, connect.NewError(connect.CodeInternal, errors.New("word context has invalid offsets"))
		}

		result = review.Compare(req.Msg.Answer, correctAnswer)

		// CLOSE on a first attempt is the one non-terminal case: no grade
		// committed, nothing revealed, client resubmits with is_retry=true.
		accentSlip = result == review.Close && review.AccentSlip(req.Msg.Answer, correctAnswer)
		if result == review.Close && !req.Msg.IsRetry && !accentSlip {
			return connect.NewResponse(&vocabv1.SubmitAnswerResponse{
				Result: checkResultToProto(result),
			}), nil
		}

		grade = review.GradeAgain
		switch {
		case result == review.Exact:
			grade = review.GradeGood
		case accentSlip:
			grade = review.GradeHard
		}
	}

	now := time.Now()
	next := review.Schedule(review.Card{
		State:         reviewCard.FsrsState,
		Stability:     reviewCard.Stability,
		Difficulty:    reviewCard.Difficulty,
		Reps:          reviewCard.Reps,
		Lapses:        reviewCard.Lapses,
		ScheduledDays: reviewCard.ScheduledDays,
		Due:           reviewCard.NextReviewAt.Time,
		LastReview:    reviewCard.LastReviewedAt.Time,
		FuzzSeed:      reviewCard.ID.String(),
	}, grade, now)

	skill := skillForReviewMode(req.Msg.Mode)
	outcome := 0.0
	switch {
	case result == review.Exact:
		outcome = 1.0
	case accentSlip:
		outcome = review.AccentSlipWeight
	}
	const evidenceSource = "scheduled_review"
	weight := mastery.SourceWeight(evidenceSource)

	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	defer tx.Rollback(ctx)
	qtx := h.db.WithTx(tx)

	// The composite as it stands before this answer. A skill exercised for
	// the first time inherits this as its prior, so introducing the skill
	// does not move the number -- only the answer below does.
	priorRows, err := qtx.GetWordMasteryForWord(ctx, userWordID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	priorComposite := mastery.Composite(toSkillStates(priorRows))

	masteryRow, err := qtx.GetWordMastery(ctx, db.GetWordMasteryParams{
		UserWordID: userWordID,
		Skill:      skill,
		TargetForm: reviewCard.TargetForm,
	})
	if err != nil {
		masteryRow, err = qtx.UpsertWordMasteryBase(ctx, db.UpsertWordMasteryBaseParams{
			UserWordID: userWordID,
			Skill:      skill,
			TargetForm: reviewCard.TargetForm,
		})
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
	}

	// First direct evidence for this skill and no probe prior of its own:
	// seed the prior from the word's current level so the composite is
	// continuous across the skill's introduction.
	if priorComposite > 0 && masteryRow.ProvisionalStrength == 0 &&
		masteryRow.VerifiedPositiveWeight == 0 && masteryRow.VerifiedNegativeWeight == 0 {
		if err := qtx.SeedSkillPriorFromComposite(ctx, db.SeedSkillPriorFromCompositeParams{
			UserWordID:             userWordID,
			Skill:                  skill,
			TargetForm:             reviewCard.TargetForm,
			ProvisionalProbability: priorComposite,
			ProvisionalStrength:    mastery.NewSkillPriorStrength,
			ModelVersion:           mastery.ModelVersion,
		}); err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		masteryRow.ProvisionalProbability = priorComposite
		masteryRow.ProvisionalStrength = mastery.NewSkillPriorStrength
	}

	masteryState := mastery.State{
		ProvisionalProbability: masteryRow.ProvisionalProbability,
		ProvisionalStrength:    masteryRow.ProvisionalStrength,
		VerifiedPositive:       masteryRow.VerifiedPositiveWeight,
		VerifiedNegative:       masteryRow.VerifiedNegativeWeight,
	}
	masteryState = mastery.ApplyEvidence(masteryState, outcome, weight)
	skillScore := mastery.SkillScore(masteryState, priorComposite)

	var latencyMs pgtype.Int4
	if req.Msg.LatencyMs > 0 {
		latencyMs = pgtype.Int4{Int32: req.Msg.LatencyMs, Valid: true}
	}
	if _, err := qtx.UpdateWordMastery(ctx, db.UpdateWordMasteryParams{
		UserWordID:             userWordID,
		Skill:                  skill,
		TargetForm:             reviewCard.TargetForm,
		VerifiedPositiveWeight: masteryState.VerifiedPositive,
		VerifiedNegativeWeight: masteryState.VerifiedNegative,
		MasteryProbability:     skillScore,
		LastEvidenceAt:         pgtype.Timestamptz{Time: now, Valid: true},
		ModelVersion:           mastery.ModelVersion,
	}); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	masteryRows, err := qtx.GetWordMasteryForWord(ctx, userWordID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	masteryScore := mastery.Composite(toSkillStates(masteryRows))
	status := review.StatusFor(masteryScore, false)
	hasContext, err := qtx.HasWordContext(ctx, userWordID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	nextReviewMode := chooseNextReviewMode(masteryScore, hasContext)
	if _, err := qtx.InsertEvidenceEvent(ctx, db.InsertEvidenceEventParams{
		UserWordID:   userWordID,
		ReviewCardID: reviewCard.ID,
		Skill:        skill,
		Source:       evidenceSource,
		TargetForm:   reviewCard.TargetForm,
		Outcome:      outcome,
		Weight:       weight,
		LatencyMs:    latencyMs,
		SourceID:     reviewCard.ID,
		Metadata:     []byte("{}"),
		// Raw answer as typed/picked, for the set-review recap. Grading has
		// already happened above; this is display-only.
		SubmittedAnswer: cappedSubmittedAnswer(req.Msg.Answer),
		// The same composite computed just above and cached onto
		// user_words.mastery_score, snapshotted so the word page can plot how
		// mastery moved rather than only where it currently stands.
		MasteryAfter: pgtype.Float8{Float64: masteryScore, Valid: true},
	}); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if _, err := qtx.UpdateReviewCard(ctx, db.UpdateReviewCardParams{
		ID:             reviewCard.ID,
		UserWordID:     userWordID,
		Phase:          "active",
		NextReviewAt:   pgtype.Timestamptz{Time: next.Due, Valid: true},
		Stability:      next.Stability,
		Difficulty:     next.Difficulty,
		FsrsState:      next.State,
		Reps:           next.Reps,
		Lapses:         next.Lapses,
		ScheduledDays:  next.ScheduledDays,
		LastReviewedAt: pgtype.Timestamptz{Time: next.LastReview, Valid: true},
		NextReviewMode: nextReviewMode,
	}); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if _, err := qtx.UpdateUserWordMasteryCache(ctx, db.UpdateUserWordMasteryCacheParams{
		ID:           userWordID,
		UserID:       userID,
		MasteryScore: masteryScore,
		Status:       status,
	}); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	updated, err := qtx.UpdateUserWordScheduleCache(ctx, db.UpdateUserWordScheduleCacheParams{
		ID:             userWordID,
		UserID:         userID,
		NextReviewAt:   pgtype.Timestamptz{Time: next.Due, Valid: true},
		NextReviewMode: nextReviewMode,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if practiceSessionItemID.Valid {
		sessionID, err := qtx.CompletePracticeSessionItem(ctx, db.CompletePracticeSessionItemParams{
			ID: practiceSessionItemID, UserID: userID, ReviewCardID: reviewCard.ID,
		})
		if err != nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("practice session item is not active"))
		}
		if err := qtx.CompletePracticeSessionIfFinished(ctx, sessionID); err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	analyticsProperties := map[string]any{
		"review_card_id": reviewCard.ID.String(), "mode": req.Msg.Mode.String(),
		"result": checkResultToProto(result).String(), "correct": result == review.Exact,
		"latency_ms": req.Msg.LatencyMs, "mastery_before": priorComposite,
		"mastery_after": masteryScore, "status_after": status,
		"practice_session": practiceSessionItemID.Valid,
		"language":         updated.Language, "target_language": updated.TargetLanguage,
	}
	if req.Msg.Mode == vocabv1.ReviewMode_REVIEW_MODE_TYPED_RECOGNITION {
		analyticsProperties["answer_match"] = answerMatch
	}
	h.analytics.Capture(userID.String(), "review answered", analyticsProperties)

	var frequencyRank int32
	if freq, err := h.db.GetLexemeFrequency(ctx, db.GetLexemeFrequencyParams{Language: updated.Language, Lemma: updated.Lemma, Pos: updated.Pos}); err == nil {
		frequencyRank = freq.Rank
	}
	translations, err := h.resolveWordTranslations(ctx, updated.Language, []*db.UserWord{updated})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	resp := &vocabv1.SubmitAnswerResponse{
		Result: checkResultToProto(result),
		Word:   userWordToProto(updated, frequencyRank, translations[updated.ID], false, false),
	}
	if wordContext != nil {
		// Do not send a stale ordinal back to the post-answer renderer. The
		// answer was graded from wordContext.Snippet and remains valid either
		// way; the source-passage enrichment is optional.
		if token, lookupErr := h.db.GetTextToken(ctx, db.GetTextTokenParams{
			TextID: wordContext.TextID, Position: wordContext.TokenPosition,
		}); lookupErr == nil && wordContextMatchesToken(wordContext, token) {
			resp.ContextTextId = wordContext.TextID.String()
			resp.ContextTokenPosition = wordContext.TokenPosition
		} else if lookupErr != nil {
			slog.Warn("vocab: review context token unavailable after answer", "word_context_id", wordContext.ID.String(), "err", lookupErr)
		} else {
			slog.Warn("vocab: review context token no longer matches saved target", "word_context_id", wordContext.ID.String(), "token_position", wordContext.TokenPosition)
		}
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
	targetLanguage, err := h.activeTargetLanguage(ctx, userID, req.Msg.Language)
	if err != nil {
		return nil, err
	}

	batchSize := req.Msg.BatchSize
	if batchSize <= 0 {
		batchSize = vocab.DefaultProbeBatchSize
	}
	round1Size, _ := vocab.SplitProbeRounds(batchSize)

	var centerTheta *float64
	centerSE := 0.0
	if ability, err := h.db.GetUserVocabAbility(ctx, db.GetUserVocabAbilityParams{UserID: userID, Language: req.Msg.Language, TargetLanguage: targetLanguage}); err == nil {
		centerTheta = &ability.Theta
		centerSE = ability.ThetaSe
	}

	maxProbeRank, err := h.probeMaxRank(ctx, req.Msg.Language)
	if err != nil {
		return nil, err
	}
	bands := vocab.ProbeBandsWithUncertainty(centerTheta, centerSE, maxProbeRank)
	issued, err := h.sampleProbeItems(ctx, req.Msg.Language, bands, round1Size, nil)
	if err != nil {
		return nil, err
	}
	if len(issued) == 0 {
		return nil, connect.NewError(connect.CodeInternal, errors.New("no probe items available for this language"))
	}
	rand.Shuffle(len(issued), func(i, j int) { issued[i], issued[j] = issued[j], issued[i] })

	session, err := h.db.CreateVocabProbeSession(ctx, db.CreateVocabProbeSessionParams{
		UserID: userID, Language: req.Msg.Language, TargetLanguage: targetLanguage, BatchSize: batchSize,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	manifest := make([]db.CreateVocabProbeItemsParams, len(issued))
	for i, item := range issued {
		manifest[i] = db.CreateVocabProbeItemsParams{SessionID: session.ID, ItemType: item.itemType, LemmaOrForm: item.form, Difficulty: item.difficulty, DisplayOrder: int32(i), Round: 1}
	}
	if _, err := h.db.CreateVocabProbeItems(ctx, manifest); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	storedItems, err := h.db.ListVocabProbeItems(ctx, session.ID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	refs := make([]probeItemRef, len(storedItems))
	for i, item := range storedItems {
		refs[i] = probeItemRef{id: item.ID.String(), itemType: item.ItemType, form: item.LemmaOrForm}
	}
	items, err := h.probeItemsToProto(ctx, req.Msg.Language, targetLanguage, refs)
	if err != nil {
		return nil, err
	}

	h.analytics.Capture(userID.String(), "vocabulary assessment started", map[string]any{
		"assessment_id": session.ID.String(), "language": req.Msg.Language,
		"target_language": session.TargetLanguage,
		"batch_size":      batchSize, "round_size": len(items),
	})
	return connect.NewResponse(&vocabv1.StartVocabProbeResponse{
		SessionId:   session.ID.String(),
		Items:       items,
		TotalRounds: vocab.ProbeTotalRounds,
	}), nil
}

// probeSampledItem is one real-word or pseudoword item sampled for a probe
// round, before it has a server-assigned id (see sampleProbeItems).
type probeSampledItem struct {
	itemType   string
	form       string
	difficulty float64
}

// sampleProbeItems draws a batch's worth of real-word + pseudoword items
// across bands, splitting batchSize per BandItemCounts. exclude lists forms
// already used elsewhere in the same session (vocab_probe_items has a
// per-session uniqueness constraint on lemma_or_form) -- pass nil for a
// session's first round, when nothing has been asked yet.
func (h *VocabHandler) sampleProbeItems(ctx context.Context, language string, bands []vocab.ProbeBand, batchSize int32, exclude []string) ([]probeSampledItem, error) {
	if exclude == nil {
		exclude = []string{}
	}
	realPerBand, pseudoPerBand := vocab.BandItemCounts(len(bands), batchSize)

	issued := make([]probeSampledItem, 0, batchSize)
	for _, band := range bands {
		realRows, err := h.db.SampleProbeLexemesInRankRange(ctx, db.SampleProbeLexemesInRankRangeParams{
			Language: language, Limit: realPerBand, MinRank: band.MinRank, MaxRank: band.MaxRank, ExcludeLemmas: exclude,
		})
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		for _, row := range realRows {
			issued = append(issued, probeSampledItem{itemType: vocab.ProbeItemWord, form: row.Lemma, difficulty: math.Log(float64(row.Rank))})
		}

		pseudoRows, err := h.db.SamplePseudowordsByDifficulty(ctx, db.SamplePseudowordsByDifficultyParams{
			Language: language, Limit: pseudoPerBand, MinDifficulty: band.MinDifficulty, MaxDifficulty: band.MaxDifficulty, ExcludeForms: exclude,
		})
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		for _, row := range pseudoRows {
			issued = append(issued, probeSampledItem{itemType: vocab.ProbeItemPseudoword, form: row.Form, difficulty: row.Difficulty})
		}
	}
	return issued, nil
}

// SubmitVocabProbe scores one round of a probe session: re-derives each
// item's difficulty server-side (never trusts the client's
// item_type/difficulty, only the form + known self-report). A session runs
// vocab.ProbeTotalRounds rounds (see internal/vocab/probe.go): every round
// but the last just records responses, fits an interim (never-persisted)
// estimate from that round alone, and returns the next round's items --
// centered on the interim estimate, so the second half of the item budget
// concentrates where it's actually informative for this user instead of
// spreading thinly across the whole range in one shot. Only the final round
// fits the persisted ability estimate (against every response recorded this
// session, via irt.Posterior), applies AdjustForFalseAlarmRate, and
// bulk-seeds the confidence-scaled provisional zone as user_words +
// word_mastery priors + inferred review cards. No direct evidence or active
// FSRS history is fabricated for probe-seeded rows; the first real answer
// activates the card.
func (h *VocabHandler) SubmitVocabProbe(ctx context.Context, req *connect.Request[vocabv1.SubmitVocabProbeRequest]) (*connect.Response[vocabv1.SubmitVocabProbeResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	if req.Msg.Language == "" || len(req.Msg.Responses) == 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("language and responses are required"))
	}
	targetLanguage, err := h.activeTargetLanguage(ctx, userID, req.Msg.Language)
	if err != nil {
		return nil, err
	}
	sessionID, err := apiutil.ParseUUID(req.Msg.SessionId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid session_id"))
	}

	knownByItemID := make(map[pgtype.UUID]bool, len(req.Msg.Responses))
	for _, r := range req.Msg.Responses {
		itemID, err := apiutil.ParseUUID(r.ItemId)
		if err != nil || !itemID.Valid {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid probe item_id"))
		}
		if _, duplicate := knownByItemID[itemID]; duplicate {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("duplicate probe item response"))
		}
		knownByItemID[itemID] = r.Known
	}

	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	qtx := h.db.WithTx(tx)

	session, err := qtx.GetVocabProbeSessionForUpdate(ctx, db.GetVocabProbeSessionForUpdateParams{ID: sessionID, UserID: userID, Language: req.Msg.Language, TargetLanguage: targetLanguage})
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("no active probe session"))
	}
	issued, err := qtx.GetPendingVocabProbeItemsForSubmit(ctx, db.GetPendingVocabProbeItemsForSubmitParams{ID: sessionID, UserID: userID, Language: req.Msg.Language, Round: session.Round})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if len(issued) == 0 || len(issued) != len(knownByItemID) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("responses must exactly match the active probe round"))
	}

	var roundRealResponses []irt.Response
	responseRows := make([]db.InsertVocabProbeResponsesParams, 0, len(issued))
	for _, row := range issued {
		known, ok := knownByItemID[row.ID]
		if !ok {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("response item was not issued for this session"))
		}
		if row.ItemType == vocab.ProbeItemWord {
			roundRealResponses = append(roundRealResponses, irt.Response{Difficulty: row.Difficulty, Known: known})
		}
		responseRows = append(responseRows, db.InsertVocabProbeResponsesParams{
			UserID: userID, Language: req.Msg.Language, TargetLanguage: targetLanguage, ItemType: row.ItemType,
			LemmaOrForm: row.LemmaOrForm, Difficulty: row.Difficulty, Known: known, SessionID: sessionID, ProbeItemID: row.ID,
		})
	}
	if _, err := qtx.InsertVocabProbeResponses(ctx, responseRows); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	// Default prior for a learner with no prior probe: a mildly informative
	// N(ln(1100), 1.5) rather than a near-flat N(ln(1000), 3.0). The tighter
	// SE pulls a noisy cold-start fit toward the population center so a
	// single lucky/unlucky session can't swing the seeded count as far;
	// genuine outliers still move off it within a session or two.
	priorTheta, priorSE := math.Log(1100), vocab.ProbeColdStartSE
	if ability, err := qtx.GetUserVocabAbilityForUpdate(ctx, db.GetUserVocabAbilityForUpdateParams{UserID: userID, Language: req.Msg.Language, TargetLanguage: targetLanguage}); err == nil {
		priorTheta, priorSE = ability.Theta, ability.ThetaSe
		elapsedDays := max(time.Since(ability.UpdatedAt.Time).Hours()/24, 0)
		priorSE = math.Sqrt(priorSE*priorSE + 0.0004*elapsedDays)
	}

	if session.Round < vocab.ProbeTotalRounds {
		return h.submitInterimProbeRound(ctx, qtx, tx, req, sessionID, userID, session, issued, roundRealResponses, priorTheta, priorSE)
	}

	// Final round: fit the persisted estimate against every response
	// recorded this session, not just this round's, so it reflects the
	// complete evidence rather than only the last (most-targeted) batch.
	allResponses, err := qtx.GetVocabProbeResponsesForSession(ctx, db.GetVocabProbeResponsesForSessionParams{SessionID: sessionID, UserID: userID})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	var realResponses []irt.Response
	var pseudoKnown []bool
	for _, row := range allResponses {
		if row.ItemType == vocab.ProbeItemWord {
			realResponses = append(realResponses, irt.Response{Difficulty: row.Difficulty, Known: row.Known})
		} else {
			pseudoKnown = append(pseudoKnown, row.Known)
		}
	}
	if len(realResponses) == 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("no recognized real-word responses"))
	}

	theta, thetaSE, ok := irt.Posterior(priorTheta, priorSE, realResponses)
	if !ok {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("could not fit an ability estimate from these responses -- try a batch spanning a wider range of known/unknown words"))
	}
	falseAlarmRate := irt.FalseAlarmRate(pseudoKnown)
	theta, thetaSE = vocab.AdjustForFalseAlarmRate(theta, thetaSE, falseAlarmRate, priorTheta, priorSE)

	// Always persisted -- even a hard-reject keeps the (unchanged) prior --
	// so a session always leaves an ability estimate behind for the next
	// session to center its bands on and refine, rather than resetting to
	// no estimate at all.
	if err := qtx.UpsertUserVocabAbility(ctx, db.UpsertUserVocabAbilityParams{
		UserID: userID, Language: req.Msg.Language, TargetLanguage: targetLanguage, Theta: theta, ThetaSe: thetaSE, FalseAlarmRate: falseAlarmRate,
	}); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if _, err := qtx.CompleteVocabProbeSession(ctx, db.CompleteVocabProbeSessionParams{
		ID:             sessionID,
		Theta:          pgtype.Float8{Float64: theta, Valid: true},
		ThetaSe:        pgtype.Float8{Float64: thetaSE, Valid: true},
		FalseAlarmRate: pgtype.Float8{Float64: falseAlarmRate, Valid: true},
		UserID:         userID,
	}); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	maxProbeRank, err := qtx.GetMaxProbeLexemeRank(ctx, req.Msg.Language)
	if err != nil || maxProbeRank <= 0 {
		return nil, connect.NewError(connect.CodeInternal, errors.New("probe lexicon unavailable"))
	}

	var newlyKnown int32
	var missingSenseLexemeIDs []string
	var backfillLexemeIDs, backfillUserWordIDs []string
	zone := vocab.ComputeSeedZone(theta, thetaSE, maxProbeRank)
	if zone.ProvisionalBoundaryRank > 0 {
		lemmaRows, err := qtx.GetProbeLexemesUpToRank(ctx, db.GetProbeLexemesUpToRankParams{
			Language: req.Msg.Language, Rank: zone.ProvisionalBoundaryRank,
		})
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		if len(lemmaRows) > 0 {
			lemmas := make([]string, len(lemmaRows))
			statuses := make([]string, len(lemmaRows))
			masteryScores := make([]float64, len(lemmaRows))
			priorStrengths := make([]float64, len(lemmaRows))
			nextReviewAts := make([]pgtype.Timestamptz, len(lemmaRows))
			probabilities := make([]float64, len(lemmaRows))
			for i, row := range lemmaRows {
				probabilities[i] = vocab.ProbePosteriorConfidenceForRank(row.Rank, theta, thetaSE)
			}
			for i, row := range lemmaRows {
				confidence := probabilities[i]

				lemmas[i] = row.Lemma
				statuses[i] = review.StatusFor(confidence, false)
				masteryScores[i] = confidence
				priorStrengths[i] = vocab.ProbePriorStrength
				nextReviewAts[i] = pgtype.Timestamptz{}
			}
			if _, err := qtx.UpsertLemmaProbeEvidence(ctx, db.UpsertLemmaProbeEvidenceParams{
				UserID: userID, Language: req.Msg.Language, TargetLanguage: targetLanguage,
				SessionID:     sessionID,
				Lemmas:        lemmas,
				Probabilities: masteryScores,
				Strengths:     priorStrengths,
			}); err != nil {
				return nil, connect.NewError(connect.CodeInternal, err)
			}

			// Seed-zone lexemes with no dictionary or LLM sense at all
			// yet -- SeedProvisionalKnownWords below still seeds them
			// (known/inferred status shouldn't wait on a definition
			// existing), but with a blank translation. Collected here so
			// an async pass can generate and backfill one after this
			// transaction commits.
			missingSenses, err := qtx.GetSeedZoneLexemesMissingSenses(ctx, db.GetSeedZoneLexemesMissingSensesParams{
				Lemmas: lemmas, Language: req.Msg.Language, TargetLanguage: targetLanguage,
				MinPosShare: vocab.MinSeedPosShare,
			})
			if err != nil {
				return nil, connect.NewError(connect.CodeInternal, err)
			}
			missingSenseLexemeIDs = make([]string, len(missingSenses))
			for i, row := range missingSenses {
				missingSenseLexemeIDs[i] = row.LexemeID.String()
			}

			// One lemma can now seed several lexemes: spaCy tags "que"
			// SCONJ ~70% of the time and PRON ~30%, and a learner who
			// knows the spelling knows both. See
			// SeedProvisionalKnownWords.
			created, err := qtx.SeedProvisionalKnownWords(ctx, db.SeedProvisionalKnownWordsParams{
				UserID: userID, Language: req.Msg.Language, TargetLanguage: targetLanguage,
				Lemmas:        lemmas,
				Statuses:      statuses,
				MasteryScores: masteryScores,
				NextReviewAts: nextReviewAts,
				MinPosShare:   vocab.MinSeedPosShare,
			})
			if err != nil {
				return nil, connect.NewError(connect.CodeInternal, err)
			}
			if len(created) > 0 {
				ids := make([]pgtype.UUID, len(created))
				distinctLemmas := make(map[string]struct{}, len(created))
				backfillLexemeIDs = make([]string, len(created))
				backfillUserWordIDs = make([]string, len(created))
				for i, row := range created {
					ids[i] = row.ID
					distinctLemmas[row.Lemma] = struct{}{}
					backfillLexemeIDs[i] = row.LexemeID.String()
					backfillUserWordIDs[i] = row.ID.String()
				}
				if err := qtx.InsertProbeWordSources(ctx, db.InsertProbeWordSourcesParams{ProbeSessionID: sessionID, UserWordIds: ids}); err != nil {
					return nil, connect.NewError(connect.CodeInternal, err)
				}
				// Reported as words learned, so count spellings rather
				// than lexemes -- the user did not answer four questions
				// about "como".
				newlyKnown = int32(len(distinctLemmas))
			}
			owned, err := qtx.ListProbeOwnedWordRanks(ctx, db.ListProbeOwnedWordRanksParams{UserID: userID, Language: req.Msg.Language})
			if err != nil {
				return nil, connect.NewError(connect.CodeInternal, err)
			}
			// Priors are refit for every probe-owned lexeme.
			ownedIDs := make([]pgtype.UUID, len(owned))
			masteryScores = make([]float64, len(owned))
			priorStrengths = make([]float64, len(owned))
			for i, row := range owned {
				confidence := vocab.ProbePosteriorConfidenceForRank(row.Rank, theta, thetaSE)
				ownedIDs[i], masteryScores[i], priorStrengths[i] = row.UserWordID, confidence, vocab.ProbePriorStrength
			}
			if _, err := qtx.SeedWordMasteryPriors(ctx, db.SeedWordMasteryPriorsParams{
				UserWordIds:   ownedIDs,
				Probabilities: masteryScores,
				Strengths:     priorStrengths,
			}); err != nil {
				return nil, connect.NewError(connect.CodeInternal, err)
			}
			if _, err := qtx.RefreshUserWordCachesFromMastery(ctx, ownedIDs); err != nil {
				return nil, connect.NewError(connect.CodeInternal, err)
			}
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	// Best-effort, after commit: the seeded words above already carry
	// "known" status regardless of whether a definition exists yet. Enqueue
	// failure never fails the probe submission -- the words stay seeded with
	// a blank translation and pick up a definition whenever this lemma next
	// gets translated some other way (e.g. HandleTranslate, if it shows up
	// in a submitted text).
	if len(missingSenseLexemeIDs) > 0 {
		if err := jobs.EnqueueLemmaSenseGeneration(ctx, h.jobsClient, req.Msg.Language, targetLanguage, missingSenseLexemeIDs,
			asynq.MaxRetry(6), asynq.TaskID("generate-lemma-senses:"+sessionID.String())); err != nil {
			slog.Error("vocab: failed to enqueue lemma sense generation", "session_id", sessionID.String(), "err", err)
		}
	}

	// Independent of the enqueue above: any newly-seeded word that already
	// occurs in a text the user has analyzed gets a real example-sentence
	// context instead of waiting to be met again later. Same best-effort,
	// after-commit convention.
	if len(backfillLexemeIDs) > 0 {
		if err := jobs.EnqueueProbeWordContextBackfill(ctx, h.jobsClient, userID.String(), req.Msg.Language,
			backfillLexemeIDs, backfillUserWordIDs,
			asynq.MaxRetry(6), asynq.TaskID("backfill-probe-contexts:"+sessionID.String())); err != nil {
			slog.Error("vocab: failed to enqueue probe word context backfill", "session_id", sessionID.String(), "err", err)
		}
	}
	h.analytics.Capture(userID.String(), "vocabulary assessment completed", map[string]any{
		"assessment_id": sessionID.String(), "language": req.Msg.Language,
		"target_language":      targetLanguage,
		"estimated_rank":       int32(math.Round(math.Exp(theta))),
		"estimate_uncertainty": thetaSE, "false_alarm_rate": falseAlarmRate,
		"newly_known_words": newlyKnown, "response_count": len(allResponses),
	})
	return connect.NewResponse(&vocabv1.SubmitVocabProbeResponse{
		Ability:         vocabAbilityToProto(theta, thetaSE, maxProbeRank),
		NewlyKnownWords: newlyKnown,
	}), nil
}

// submitInterimProbeRound handles a non-final round's submission (called
// from within SubmitVocabProbe's still-open transaction): it fits an
// interim ability estimate from this round's responses alone -- used only
// to center the next round's item bands, never persisted and never
// returned to the client -- samples and issues that next round, and
// advances the session. No ability estimate is finalized and nothing is
// bulk-seeded until the last round.
func (h *VocabHandler) submitInterimProbeRound(
	ctx context.Context,
	qtx *db.Queries,
	tx pgx.Tx,
	req *connect.Request[vocabv1.SubmitVocabProbeRequest],
	sessionID pgtype.UUID,
	userID pgtype.UUID,
	session *db.VocabProbeSession,
	issued []*db.GetPendingVocabProbeItemsForSubmitRow,
	roundRealResponses []irt.Response,
	priorTheta, priorSE float64,
) (*connect.Response[vocabv1.SubmitVocabProbeResponse], error) {
	if len(roundRealResponses) == 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("no recognized real-word responses"))
	}
	interimTheta, interimSE, ok := irt.Posterior(priorTheta, priorSE, roundRealResponses)
	if !ok {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("could not fit an interim ability estimate -- try a batch spanning a wider range of known/unknown words"))
	}

	maxProbeRank, err := qtx.GetMaxProbeLexemeRank(ctx, req.Msg.Language)
	if err != nil || maxProbeRank <= 0 {
		return nil, connect.NewError(connect.CodeInternal, errors.New("probe lexicon unavailable"))
	}
	_, nextRoundSize := vocab.SplitProbeRounds(session.BatchSize)
	bands := vocab.ProbeBandsWithUncertainty(&interimTheta, interimSE, maxProbeRank)

	// vocab_probe_items has a per-session uniqueness constraint on
	// lemma_or_form: exclude what this round already asked about so the
	// next round's sampling can't collide with it.
	exclude := make([]string, len(issued))
	for i, row := range issued {
		exclude[i] = row.LemmaOrForm
	}
	nextItems, err := h.sampleProbeItems(ctx, req.Msg.Language, bands, nextRoundSize, exclude)
	if err != nil {
		return nil, err
	}
	if len(nextItems) == 0 {
		return nil, connect.NewError(connect.CodeInternal, errors.New("no probe items available for the next round"))
	}
	rand.Shuffle(len(nextItems), func(i, j int) { nextItems[i], nextItems[j] = nextItems[j], nextItems[i] })

	nextRound := session.Round + 1
	// issued holds exactly this round's items, so its length is the next
	// display_order to continue from -- valid as long as ProbeTotalRounds
	// stays at 2, so there's only ever one round before this.
	baseOrder := int32(len(issued))
	manifest := make([]db.CreateVocabProbeItemsParams, len(nextItems))
	for i, item := range nextItems {
		manifest[i] = db.CreateVocabProbeItemsParams{
			SessionID: sessionID, ItemType: item.itemType, LemmaOrForm: item.form,
			Difficulty: item.difficulty, DisplayOrder: baseOrder + int32(i), Round: nextRound,
		}
	}
	if _, err := qtx.CreateVocabProbeItems(ctx, manifest); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if _, err := qtx.AdvanceVocabProbeSessionRound(ctx, db.AdvanceVocabProbeSessionRoundParams{ID: sessionID, UserID: userID}); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	storedItems, err := qtx.ListVocabProbeItemsForRound(ctx, db.ListVocabProbeItemsForRoundParams{SessionID: sessionID, Round: nextRound})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	refs := make([]probeItemRef, len(storedItems))
	for i, item := range storedItems {
		refs[i] = probeItemRef{id: item.ID.String(), itemType: item.ItemType, form: item.LemmaOrForm}
	}
	responseItems, err := h.probeItemsToProto(ctx, req.Msg.Language, session.TargetLanguage, refs)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&vocabv1.SubmitVocabProbeResponse{NextRoundItems: responseItems}), nil
}

func (h *VocabHandler) GetVocabAbility(ctx context.Context, req *connect.Request[vocabv1.GetVocabAbilityRequest]) (*connect.Response[vocabv1.GetVocabAbilityResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	if req.Msg.Language == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("language is required"))
	}

	targetLanguage, err := h.activeTargetLanguage(ctx, userID, req.Msg.Language)
	if err != nil {
		return nil, err
	}
	ability, err := h.db.GetUserVocabAbility(ctx, db.GetUserVocabAbilityParams{UserID: userID, Language: req.Msg.Language, TargetLanguage: targetLanguage})
	if err != nil {
		return connect.NewResponse(&vocabv1.GetVocabAbilityResponse{HasEstimate: false}), nil
	}
	maxProbeRank, err := h.probeMaxRank(ctx, req.Msg.Language)
	if err != nil {
		return nil, err
	}

	return connect.NewResponse(&vocabv1.GetVocabAbilityResponse{
		Ability:     vocabAbilityToProto(ability.Theta, ability.ThetaSe, maxProbeRank),
		HasEstimate: true,
	}), nil
}

func vocabAbilityToProto(theta, thetaSE float64, maxRank int32) *vocabv1.VocabAbility {
	toRank := func(t float64) int32 {
		rank := math.Exp(t)
		if rank < 1 {
			return 1
		}
		if rank > float64(maxRank) {
			return maxRank
		}
		return int32(rank)
	}
	return &vocabv1.VocabAbility{
		Theta:             theta,
		ThetaSe:           thetaSE,
		EstimatedRank:     toRank(theta),
		EstimatedRankLow:  toRank(theta - vocabAbilityZScore*thetaSE),
		EstimatedRankHigh: toRank(theta + vocabAbilityZScore*thetaSE),
		Precision:         vocab.ProbePrecision(thetaSE),
	}
}

// probeMaxRank returns the populated upper bound of a language's dense
// probe scale. The static ceiling keeps probe calibration/pseudoword data in
// the supported product range even if a future source artifact is larger.
func (h *VocabHandler) probeMaxRank(ctx context.Context, language string) (int32, error) {
	maxRank, err := h.db.GetMaxProbeLexemeRank(ctx, language)
	if err != nil {
		return 0, connect.NewError(connect.CodeInternal, err)
	}
	if maxRank <= 0 {
		return 0, connect.NewError(connect.CodeFailedPrecondition, errors.New("no probe lexemes available for this language"))
	}
	if maxRank > vocab.ProbeMaxRank {
		return vocab.ProbeMaxRank, nil
	}
	return maxRank, nil
}

// recallAnswer is the blanked surface form a recall card expects: the
// snippet's [start_offset, end_offset) rune window. ok is false for invalid
// offsets.
func recallAnswer(wc *db.WordContext) (answer string, ok bool) {
	runes := []rune(wc.Snippet)
	start, end := wc.StartOffset, wc.EndOffset
	if start < 0 || end > int32(len(runes)) || start > end {
		return "", false
	}
	return string(runes[start:end]), true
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

// submittedAnswerRunes caps how much of a learner's raw answer we snapshot
// onto evidence_events.submitted_answer. Recall/recognition answers are a word
// or short phrase; this only guards against a pathological paste.
const submittedAnswerRunes = 512

func cappedSubmittedAnswer(answer string) string {
	answer = strings.TrimSpace(answer)
	runes := []rune(answer)
	if len(runes) > submittedAnswerRunes {
		return string(runes[:submittedAnswerRunes])
	}
	return answer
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

// canonicalVocabPOS keeps API-created lexemes aligned with the analyzer's
// dictionary identity. AUX is folded into VERB because the seeded dictionary
// has no AUX entries and the analyzer uses the same fallback.
func canonicalVocabPOS(pos string) string {
	if pos == "AUX" {
		return "VERB"
	}
	return pos
}

func userWordToProto(row *db.UserWord, frequencyRank int32, wt wordTranslation, isAssessmentEstimate, isImportEstimate bool) *vocabv1.UserWord {
	word := &vocabv1.UserWord{
		Id:                   row.ID.String(),
		Language:             row.Language,
		Lemma:                row.Lemma,
		Status:               row.Status,
		CreatedAt:            row.CreatedAt.Time.Format(time.RFC3339Nano),
		FrequencyRank:        frequencyRank,
		MasteryScore:         row.MasteryScore,
		Translation:          wt.Translation,
		AltTranslations:      wt.AltTranslations,
		NextReviewMode:       nextReviewModeForWord(row),
		Pos:                  row.Pos,
		LexemeSenseId:        uuidString(row.LexemeSenseID),
		IsAssessmentEstimate: isAssessmentEstimate,
		IsImportEstimate:     isImportEstimate,
	}
	if row.NextReviewAt.Valid {
		word.NextReviewAt = row.NextReviewAt.Time.Format(time.RFC3339Nano)
	}
	return word
}

func userWordIDs(words []*db.UserWord) []pgtype.UUID {
	ids := make([]pgtype.UUID, len(words))
	for i, word := range words {
		ids[i] = word.ID
	}
	return ids
}

// assessmentEstimateWordIDs returns words whose current mastery tier is
// still based only on a vocabulary assessment. The provenance is deliberately
// separate from the tier: an inferred "Learning" word and a review-backed
// "Learning" word use the same label but should not imply the same evidence.
func (h *VocabHandler) assessmentEstimateWordIDs(ctx context.Context, userID pgtype.UUID, language string, ids []pgtype.UUID) (map[pgtype.UUID]bool, error) {
	result := make(map[pgtype.UUID]bool)
	if len(ids) == 0 {
		return result, nil
	}
	rows, err := h.db.ListAssessmentEstimateWordIDs(ctx, db.ListAssessmentEstimateWordIDsParams{
		UserID: userID, Language: language, Ids: ids,
	})
	if err != nil {
		return nil, err
	}
	for _, id := range rows {
		result[id] = true
	}
	return result, nil
}

// importEstimateWordIDs returns Anki-sourced words that have not yet received
// direct review evidence in this app. Import provenance remains durable for
// future re-import conflict handling; the provisional UI treatment does not.
func (h *VocabHandler) importEstimateWordIDs(ctx context.Context, userID pgtype.UUID, language string, ids []pgtype.UUID) (map[pgtype.UUID]bool, error) {
	result := make(map[pgtype.UUID]bool)
	if len(ids) == 0 {
		return result, nil
	}
	rows, err := h.db.ListAnkiEstimateWordIDs(ctx, db.ListAnkiEstimateWordIDsParams{
		UserID: userID, Language: language, Ids: ids,
	})
	if err != nil {
		return nil, err
	}
	for _, id := range rows {
		result[id] = true
	}
	return result, nil
}

// wordTranslation is a default, sentence-free translation for a saved
// word -- see resolveWordTranslations.
type wordTranslation struct {
	Translation     string
	AltTranslations []string
}

// resolveWordTranslations returns the gloss snapshotted when the word was
// saved -- the sense it was first met in, or the lexeme's primary sense when
// that occurrence was unresolved. Contextual glosses are deliberately not
// promoted here: an occurrence of "libros" may translate as "books", while
// the card must still say "book". A user_words row is unique by lexeme_id,
// so this cannot fall back across POS as the former lemma-only model did.
// It can now span meanings within one lexeme, which is the point -- the
// word's other senses are listed on its page rather than being separate
// vocabulary the learner has to collect.
func (h *VocabHandler) resolveWordTranslations(ctx context.Context, language string, words []*db.UserWord) (map[pgtype.UUID]wordTranslation, error) {
	result := make(map[pgtype.UUID]wordTranslation, len(words))
	for _, w := range words {
		if !usableTranslation(w.Translation) {
			continue
		}
		result[w.ID] = wordTranslation{Translation: w.Translation}
	}
	return result, nil
}

// resolvePromptTranslations returns the saved sense's canonical gloss. The
// context parameter remains in the signature for the card builder's batched
// flow, but no longer selects a different dictionary sense: selecting a
// random context must never change what a card tests.
func (h *VocabHandler) resolvePromptTranslations(ctx context.Context, language string, words []*db.UserWord, contexts map[pgtype.UUID]*db.WordContext) (map[pgtype.UUID]string, error) {
	result := make(map[pgtype.UUID]string, len(words))
	for _, word := range words {
		if usableTranslation(word.Translation) {
			result[word.ID] = word.Translation
		}
	}
	return result, nil
}

// probeItemRef is the part of a stored probe item the client-facing proto is
// built from, so Start and the interim round (whose sqlc row types differ)
// share one conversion.
type probeItemRef struct {
	id       string
	itemType string
	form     string
}

// probeItemsToProto builds the ProbeItems for a round, attaching each real
// word's POS and gloss. Those fields are for the post-answer reveal and are
// left empty for pseudowords. A failed or empty gloss lookup degrades to a
// bare item rather than failing the round.
func (h *VocabHandler) probeItemsToProto(ctx context.Context, language, targetLanguage string, refs []probeItemRef) ([]*vocabv1.ProbeItem, error) {
	lemmas := make([]string, 0, len(refs))
	for _, ref := range refs {
		if ref.itemType == vocab.ProbeItemWord {
			lemmas = append(lemmas, ref.form)
		}
	}
	type gloss struct{ pos, definition string }
	glosses := make(map[string]gloss, len(lemmas))
	if len(lemmas) > 0 {
		rows, err := h.db.ListProbeItemGlosses(ctx, db.ListProbeItemGlossesParams{Language: language, TargetLanguage: targetLanguage, Lemmas: lemmas})
		if err != nil {
			slog.Warn("vocab: probe gloss lookup failed", "err", err)
		}
		for _, row := range rows {
			glosses[row.Lemma] = gloss{pos: row.Pos, definition: row.Translation}
		}
	}
	items := make([]*vocabv1.ProbeItem, len(refs))
	for i, ref := range refs {
		g := glosses[ref.form]
		items[i] = &vocabv1.ProbeItem{ItemType: ref.itemType, Form: ref.form, ItemId: ref.id, Pos: g.pos, Definition: g.definition}
	}
	return items, nil
}

// EstimateVocabProbe fits a throwaway ability estimate from the session's
// persisted earlier rounds plus the current round's answers so far, with the
// same prior, posterior and false-alarm adjustment SubmitVocabProbe uses, so
// the live meter converges on the number the recap will show. It writes
// nothing.
func (h *VocabHandler) EstimateVocabProbe(ctx context.Context, req *connect.Request[vocabv1.EstimateVocabProbeRequest]) (*connect.Response[vocabv1.EstimateVocabProbeResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	if req.Msg.Language == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("language is required"))
	}
	targetLanguage, err := h.activeTargetLanguage(ctx, userID, req.Msg.Language)
	if err != nil {
		return nil, err
	}
	sessionID, err := apiutil.ParseUUID(req.Msg.SessionId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid session_id"))
	}

	round, err := h.db.GetVocabProbeSessionRound(ctx, db.GetVocabProbeSessionRoundParams{ID: sessionID, UserID: userID, Language: req.Msg.Language, TargetLanguage: targetLanguage})
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("no active probe session"))
	}
	items, err := h.db.ListVocabProbeSessionItems(ctx, db.ListVocabProbeSessionItemsParams{ID: sessionID, UserID: userID, Language: req.Msg.Language, TargetLanguage: targetLanguage})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	currentRound := make(map[pgtype.UUID]*db.ListVocabProbeSessionItemsRow, len(items))
	for _, item := range items {
		if item.Round == round {
			currentRound[item.ID] = item
		}
	}

	var realResponses []irt.Response
	var pseudoKnown []bool
	// Earlier rounds are already persisted; this round's answers come from the
	// client and are checked against the manifest so an unknown id is an error
	// rather than a silent skip.
	persisted, err := h.db.GetVocabProbeResponsesForSession(ctx, db.GetVocabProbeResponsesForSessionParams{SessionID: sessionID, UserID: userID})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	for _, row := range persisted {
		if row.ItemType == vocab.ProbeItemWord {
			realResponses = append(realResponses, irt.Response{Difficulty: row.Difficulty, Known: row.Known})
		} else {
			pseudoKnown = append(pseudoKnown, row.Known)
		}
	}
	seen := make(map[pgtype.UUID]struct{}, len(req.Msg.Responses))
	for _, r := range req.Msg.Responses {
		itemID, err := apiutil.ParseUUID(r.ItemId)
		item, ok := currentRound[itemID]
		if err != nil || !ok {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("response item was not issued for this round"))
		}
		if _, dup := seen[itemID]; dup {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("duplicate probe item response"))
		}
		seen[itemID] = struct{}{}
		if item.ItemType == vocab.ProbeItemWord {
			realResponses = append(realResponses, irt.Response{Difficulty: item.Difficulty, Known: r.Known})
		} else {
			pseudoKnown = append(pseudoKnown, r.Known)
		}
	}

	priorTheta, priorSE := math.Log(1100), vocab.ProbeColdStartSE
	if ability, err := h.db.GetUserVocabAbility(ctx, db.GetUserVocabAbilityParams{UserID: userID, Language: req.Msg.Language, TargetLanguage: targetLanguage}); err == nil {
		priorTheta, priorSE = ability.Theta, ability.ThetaSe
		elapsedDays := max(time.Since(ability.UpdatedAt.Time).Hours()/24, 0)
		priorSE = math.Sqrt(priorSE*priorSE + 0.0004*elapsedDays)
	}

	theta, thetaSE := priorTheta, priorSE
	if len(realResponses) > 0 {
		fitTheta, fitSE, ok := irt.Posterior(priorTheta, priorSE, realResponses)
		if !ok {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("could not fit an ability estimate"))
		}
		theta, thetaSE = fitTheta, fitSE
		if len(pseudoKnown) >= vocab.ProbeMinPseudowordsForFalseAlarm {
			theta, thetaSE = vocab.AdjustForFalseAlarmRate(theta, thetaSE, irt.FalseAlarmRate(pseudoKnown), priorTheta, priorSE)
		}
	}
	fakeClaims := int32(0)
	for _, known := range pseudoKnown {
		if known {
			fakeClaims++
		}
	}

	maxProbeRank, err := h.probeMaxRank(ctx, req.Msg.Language)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&vocabv1.EstimateVocabProbeResponse{
		Ability:    vocabAbilityToProto(theta, thetaSE, maxProbeRank),
		FakeClaims: fakeClaims,
	}), nil
}
