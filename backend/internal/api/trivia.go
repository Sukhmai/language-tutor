package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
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
	triviav1 "github.com/sukhmai/language-tutor/internal/gen/trivia/v1"
	triviav1connect "github.com/sukhmai/language-tutor/internal/gen/trivia/v1/triviav1connect"
	"github.com/sukhmai/language-tutor/internal/jobs"
	"github.com/sukhmai/language-tutor/internal/trivia"
	"github.com/sukhmai/language-tutor/internal/vocab"
)

type TriviaHandler struct {
	db        *db.Queries
	pool      *pgxpool.Pool
	jobs      *asynq.Client
	analytics *analytics.Client
	catalog   *trivia.Catalog
}

var _ triviav1connect.TriviaServiceHandler = (*TriviaHandler)(nil)

func newTriviaHandler(pool *pgxpool.Pool, jobsClient *asynq.Client, analyticsClient *analytics.Client) *TriviaHandler {
	c, err := trivia.LoadCatalog()
	if err != nil {
		panic(fmt.Sprintf("load trivia catalog: %v", err))
	}
	return &TriviaHandler{db: db.New(pool), pool: pool, jobs: jobsClient, analytics: analyticsClient, catalog: c}
}

func (h *TriviaHandler) requireLanguage(language string) error {
	if language == "" {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("language is required"))
	}
	if language != h.catalog.Language {
		return connect.NewError(connect.CodeUnimplemented, errors.New("trivia is not available for this language"))
	}
	return nil
}

func (h *TriviaHandler) GetActiveTriviaRun(ctx context.Context, req *connect.Request[triviav1.GetActiveTriviaRunRequest]) (*connect.Response[triviav1.GetActiveTriviaRunResponse], error) {
	uid, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err = h.requireLanguage(req.Msg.Language); err != nil {
		return nil, err
	}
	run, err := h.db.GetActiveTriviaRun(ctx, db.GetActiveTriviaRunParams{UserID: uid, Language: req.Msg.Language})
	if errors.Is(err, pgx.ErrNoRows) {
		return connect.NewResponse(&triviav1.GetActiveTriviaRunResponse{}), nil
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	view, err := h.runView(ctx, h.db, run)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&triviav1.GetActiveTriviaRunResponse{Run: view}), nil
}

func (h *TriviaHandler) StartTriviaRun(ctx context.Context, req *connect.Request[triviav1.StartTriviaRunRequest]) (*connect.Response[triviav1.StartTriviaRunResponse], error) {
	uid, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err = h.requireLanguage(req.Msg.Language); err != nil {
		return nil, err
	}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	defer tx.Rollback(ctx)
	q := db.New(tx)
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, uid.String()+":"+req.Msg.Language); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	run, err := q.GetActiveTriviaRun(ctx, db.GetActiveTriviaRunParams{UserID: uid, Language: req.Msg.Language})
	created := false
	if errors.Is(err, pgx.ErrNoRows) {
		run, err = q.CreateTriviaRun(ctx, db.CreateTriviaRunParams{UserID: uid, Language: req.Msg.Language})
		created = true
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if created {
		if err = h.openQuestionTx(ctx, tx, q, run); err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	h.capturePresented(ctx, run)
	h.scheduleInventory(uid, req.Msg.Language)
	view, err := h.runView(ctx, h.db, run)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	h.analytics.CaptureOnce(uid.String(), "trivia run started", run.ID.String(), map[string]any{"run_id": run.ID.String(), "language": run.Language})
	return connect.NewResponse(&triviav1.StartTriviaRunResponse{Run: view}), nil
}

func (h *TriviaHandler) OpenNextTriviaQuestion(ctx context.Context, req *connect.Request[triviav1.OpenNextTriviaQuestionRequest]) (*connect.Response[triviav1.OpenNextTriviaQuestionResponse], error) {
	uid, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	runID, err := apiutil.ParseUUID(req.Msg.RunId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid run_id"))
	}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	defer tx.Rollback(ctx)
	q := db.New(tx)
	var locked pgtype.UUID
	if err = tx.QueryRow(ctx, `SELECT id FROM trivia_runs WHERE id=$1 AND user_id=$2 FOR UPDATE`, runID, uid).Scan(&locked); errors.Is(err, pgx.ErrNoRows) {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("trivia run not found"))
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	run, err := q.GetTriviaRunByID(ctx, db.GetTriviaRunByIDParams{ID: runID, UserID: uid})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if run.Status != "active" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("trivia run is not active"))
	}
	var unanswered int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM trivia_run_items WHERE run_id=$1 AND answered_at IS NULL`, run.ID).Scan(&unanswered); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if unanswered == 0 {
		if err = h.openQuestionTx(ctx, tx, q, run); err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	h.capturePresented(ctx, run)
	h.scheduleInventory(uid, run.Language)
	view, err := h.runView(ctx, h.db, run)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&triviav1.OpenNextTriviaQuestionResponse{Run: view}), nil
}

func (h *TriviaHandler) openQuestionTx(ctx context.Context, tx pgx.Tx, q *db.Queries, run *db.TriviaRun) error {
	band := trivia.Tier(run.DifficultyLevel)
	var inventoryID, targetID pgtype.UUID
	var payload []byte
	source, fallbackID := "personalized", ""
	err := tx.QueryRow(ctx, `SELECT id,target_lexeme_id,payload FROM trivia_question_inventory WHERE user_id=$1 AND language=$2 AND target_band=$3 AND status='ready' AND NOT EXISTS (SELECT 1 FROM trivia_run_items ri JOIN trivia_runs r ON r.id=ri.run_id WHERE r.user_id=$1 AND ri.target_lexeme_id=trivia_question_inventory.target_lexeme_id AND ri.presented_at > NOW()-CASE WHEN ri.result='correct' THEN INTERVAL '30 days' ELSE INTERVAL '7 days' END) ORDER BY generated_at FOR UPDATE SKIP LOCKED LIMIT 1`, run.UserID, run.Language, band).Scan(&inventoryID, &targetID, &payload)
	var question trivia.Question
	if err == nil {
		if err = json.Unmarshal(payload, &question); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE trivia_question_inventory SET status='used',used_at=NOW() WHERE id=$1`, inventoryID); err != nil {
			return err
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	} else {
		history := map[string]trivia.History{}
		rows, e := tx.Query(ctx, `SELECT l.lemma,ri.presented_at,ri.result='correct' FROM trivia_run_items ri JOIN trivia_runs r ON r.id=ri.run_id JOIN lexemes l ON l.id=ri.target_lexeme_id WHERE r.user_id=$1 AND r.language=$2 AND ri.answered_at IS NOT NULL ORDER BY ri.presented_at DESC`, run.UserID, run.Language)
		if e != nil {
			return e
		}
		for rows.Next() {
			var lemma string
			var at time.Time
			var correct bool
			if e = rows.Scan(&lemma, &at, &correct); e != nil {
				rows.Close()
				return e
			}
			if _, ok := history[lemma]; !ok {
				history[lemma] = trivia.History{At: at, Correct: correct}
			}
		}
		rows.Close()
		question = trivia.SelectFallback(h.catalog, band, history, time.Now().UnixNano())
		source = "fallback"
		fallbackID = question.ID
		payload, _ = json.Marshal(question)
		lexemes, e := q.UpsertLexemes(ctx, db.UpsertLexemesParams{Language: run.Language, Lemmas: []string{question.Lemma}, Poses: []string{question.POS}})
		if e != nil {
			return e
		}
		if len(lexemes) != 1 {
			return errors.New("fallback lexeme unavailable")
		}
		targetID = lexemes[0].ID
	}
	var position int32
	if err = tx.QueryRow(ctx, `SELECT COALESCE(MAX(position)+1,0)::int FROM trivia_run_items WHERE run_id=$1`, run.ID).Scan(&position); err != nil {
		return err
	}
	var itemID pgtype.UUID
	err = tx.QueryRow(ctx, `INSERT INTO trivia_run_items(run_id,position,inventory_id,fallback_id,source,target_lexeme_id,target_band,difficulty_level,question_payload) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`, run.ID, position, nullUUID(inventoryID), nullString(fallbackID), source, targetID, band, run.DifficultyLevel, payload).Scan(&itemID)
	return err
}

func (h *TriviaHandler) capturePresented(ctx context.Context, run *db.TriviaRun) {
	var itemID pgtype.UUID
	var source, band string
	var level int32
	if err := h.pool.QueryRow(ctx, `SELECT id,source,target_band,difficulty_level FROM trivia_run_items WHERE run_id=$1 AND answered_at IS NULL LIMIT 1`, run.ID).Scan(&itemID, &source, &band, &level); err != nil {
		return
	}
	h.analytics.CaptureOnce(run.UserID.String(), "trivia question presented", itemID.String(), map[string]any{"run_id": run.ID.String(), "item_id": itemID.String(), "language": run.Language, "source": source, "target_band": band, "difficulty_level": level})
}

func (h *TriviaHandler) SubmitTriviaRunAnswer(ctx context.Context, req *connect.Request[triviav1.SubmitTriviaRunAnswerRequest]) (*connect.Response[triviav1.SubmitTriviaRunAnswerResponse], error) {
	uid, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	runID, e := apiutil.ParseUUID(req.Msg.RunId)
	if e != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid run_id"))
	}
	itemID, e := apiutil.ParseUUID(req.Msg.ItemId)
	if e != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid item_id"))
	}
	if req.Msg.ResponseKind != "answer" && req.Msg.ResponseKind != "timeout" && req.Msg.ResponseKind != "no_buzz" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid response_kind"))
	}
	if req.Msg.SentenceIndex < 1 || req.Msg.SentenceIndex > 4 || req.Msg.RevealedWordOffset < 0 || req.Msg.ResponseMs < 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid presentation offsets"))
	}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	defer tx.Rollback(ctx)
	q := db.New(tx)
	var locked pgtype.UUID
	if err = tx.QueryRow(ctx, `SELECT i.id FROM trivia_run_items i JOIN trivia_runs r ON r.id=i.run_id WHERE i.id=$1 AND i.run_id=$2 AND r.user_id=$3 FOR UPDATE OF i,r`, itemID, runID, uid).Scan(&locked); errors.Is(err, pgx.ErrNoRows) {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("trivia item not found"))
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	item, err := q.GetTriviaRunItem(ctx, db.GetTriviaRunItemParams{ID: itemID, RunID: runID})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	run, err := q.GetTriviaRunByID(ctx, db.GetTriviaRunByIDParams{ID: runID, UserID: uid})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if item.AnsweredAt.Valid {
		_ = tx.Rollback(ctx)
		view, e := h.runView(ctx, h.db, run)
		if e != nil {
			return nil, connect.NewError(connect.CodeInternal, e)
		}
		return connect.NewResponse(&triviav1.SubmitTriviaRunAnswerResponse{Run: view}), nil
	}
	if run.Status != "active" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("trivia run is not active"))
	}
	var question trivia.Question
	if err = json.Unmarshal(item.QuestionPayload, &question); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	totalWords := 0
	for _, c := range question.Clues {
		totalWords += len(strings.Fields(c))
	}
	if int(req.Msg.RevealedWordOffset) > totalWords {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("revealed_word_offset exceeds question length"))
	}
	result, matchType, _ := trivia.Adjudicate(question, req.Msg.ResponseKind, req.Msg.Answer, req.Msg.SentenceIndex)
	correct := result == "correct"
	state := trivia.ApplyOutcome(trivia.RunState{Strikes: int32(run.Strikes), Solved: run.SolvedCount, CurrentStreak: run.CurrentStreak, LongestStreak: run.LongestStreak, DifficultyLevel: run.DifficultyLevel}, correct, req.Msg.SentenceIndex)
	strikes, solved, current, longest, level, completed := state.Strikes, state.Solved, state.CurrentStreak, state.LongestStreak, state.DifficultyLevel, state.Completed
	status := "active"
	if completed {
		status = "completed"
	}
	_, err = tx.Exec(ctx, `UPDATE trivia_run_items SET submitted_answer=$2,response_kind=$3,sentence_index=$4,revealed_word_offset=$5,response_ms=$6,result=$7,match_type=$8,answered_at=NOW() WHERE id=$1`, item.ID, req.Msg.Answer, req.Msg.ResponseKind, req.Msg.SentenceIndex, req.Msg.RevealedWordOffset, req.Msg.ResponseMs, result, matchType)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	_, err = tx.Exec(ctx, `UPDATE trivia_runs SET strikes=$2,solved_count=$3,current_streak=$4,longest_streak=$5,difficulty_level=$6,status=$7,completed_at=CASE WHEN $7='completed' THEN NOW() ELSE completed_at END WHERE id=$1`, run.ID, strikes, solved, current, longest, level, status)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	run.Strikes = int16(strikes)
	run.SolvedCount = solved
	run.CurrentStreak = current
	run.LongestStreak = longest
	run.DifficultyLevel = level
	run.Status = status
	h.analytics.CaptureOnce(uid.String(), "trivia question answered", item.ID.String(), map[string]any{"run_id": run.ID.String(), "item_id": item.ID.String(), "language": run.Language, "source": item.Source, "target_band": item.TargetBand, "difficulty_level": item.DifficultyLevel, "result": result, "match_type": matchType, "sentence_index": req.Msg.SentenceIndex, "revealed_word_offset": req.Msg.RevealedWordOffset, "strikes": strikes, "streak": current, "solved_count": solved, "latency_ms": req.Msg.ResponseMs, "wpm_band": wpmBand(req.Msg.Wpm), "strike_cause": req.Msg.ResponseKind})
	if completed {
		var previousBest int32
		_ = h.pool.QueryRow(ctx, `SELECT COALESCE(MAX(solved_count),0)::int FROM trivia_runs WHERE user_id=$1 AND language=$2 AND status='completed' AND id<>$3`, uid, run.Language, run.ID).Scan(&previousBest)
		h.analytics.CaptureOnce(uid.String(), "trivia run completed", run.ID.String(), map[string]any{"run_id": run.ID.String(), "language": run.Language, "solved_count": solved, "longest_streak": longest, "new_personal_best": solved > previousBest})
	}
	h.scheduleInventory(uid, run.Language)
	view, err := h.runView(ctx, h.db, run)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&triviav1.SubmitTriviaRunAnswerResponse{Run: view}), nil
}

func (h *TriviaHandler) AbandonTriviaRun(ctx context.Context, req *connect.Request[triviav1.AbandonTriviaRunRequest]) (*connect.Response[triviav1.AbandonTriviaRunResponse], error) {
	uid, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	id, e := apiutil.ParseUUID(req.Msg.RunId)
	if e != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid run_id"))
	}
	run, e := h.db.GetTriviaRunByID(ctx, db.GetTriviaRunByIDParams{ID: id, UserID: uid})
	if errors.Is(e, pgx.ErrNoRows) {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("trivia run not found"))
	}
	if e != nil {
		return nil, connect.NewError(connect.CodeInternal, e)
	}
	tag, e := h.pool.Exec(ctx, `UPDATE trivia_runs SET status='abandoned',abandoned_at=NOW() WHERE id=$1 AND user_id=$2 AND status='active'`, id, uid)
	if e != nil {
		return nil, connect.NewError(connect.CodeInternal, e)
	}
	ok := tag.RowsAffected() > 0
	if ok {
		h.analytics.CaptureOnce(uid.String(), "trivia run abandoned", id.String(), map[string]any{"run_id": id.String(), "language": run.Language, "solved_count": run.SolvedCount, "strikes": run.Strikes})
	}
	return connect.NewResponse(&triviav1.AbandonTriviaRunResponse{Abandoned: ok}), nil
}

func (h *TriviaHandler) SaveTriviaWord(ctx context.Context, req *connect.Request[triviav1.SaveTriviaWordRequest]) (*connect.Response[triviav1.SaveTriviaWordResponse], error) {
	uid, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	runID, e := apiutil.ParseUUID(req.Msg.RunId)
	if e != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid run_id"))
	}
	itemID, e := apiutil.ParseUUID(req.Msg.ItemId)
	if e != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid item_id"))
	}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	defer tx.Rollback(ctx)
	q := db.New(tx)
	var lexemeID pgtype.UUID
	var language string
	if err = tx.QueryRow(ctx, `SELECT i.target_lexeme_id,r.language FROM trivia_run_items i JOIN trivia_runs r ON r.id=i.run_id WHERE i.id=$1 AND i.run_id=$2 AND r.user_id=$3 AND i.answered_at IS NOT NULL`, itemID, runID, uid).Scan(&lexemeID, &language); errors.Is(err, pgx.ErrNoRows) {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("resolved trivia item not found"))
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	word, err := vocab.EnsureSavedLexeme(ctx, q, uid, lexemeID, pgtype.UUID{})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	h.analytics.CaptureOnce(uid.String(), "word saved", word.ID.String()+":trivia", map[string]any{"word_id": word.ID.String(), "language": language, "source": "trivia", "part_of_speech": word.Pos})
	return connect.NewResponse(&triviav1.SaveTriviaWordResponse{Saved: true, UserWordId: word.ID.String()}), nil
}

func (h *TriviaHandler) runView(ctx context.Context, q *db.Queries, run *db.TriviaRun) (*triviav1.TriviaRun, error) {
	best, err := q.GetTriviaPersonalBest(ctx, db.GetTriviaPersonalBestParams{UserID: run.UserID, Language: run.Language})
	if err != nil {
		return nil, err
	}
	view := &triviav1.TriviaRun{RunId: run.ID.String(), Language: run.Language, Status: run.Status, StrikesRemaining: int32(3 - run.Strikes), SolvedCount: run.SolvedCount, CurrentStreak: run.CurrentStreak, LongestStreak: run.LongestStreak, DifficultyLevel: run.DifficultyLevel, DifficultyTier: trivia.Tier(run.DifficultyLevel), PersonalBest: best}
	items, err := q.GetTriviaRunItems(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	for _, i := range items {
		if i.AnsweredAt.Valid {
			view.History = append(view.History, outcomeFor(i))
		}
	}
	if run.Status == "completed" {
		var previousBest int32
		_ = h.pool.QueryRow(ctx, `SELECT COALESCE(MAX(solved_count),0)::int FROM trivia_runs WHERE user_id=$1 AND language=$2 AND status='completed' AND id<>$3`, run.UserID, run.Language, run.ID).Scan(&previousBest)
		recap := &triviav1.TriviaRecap{SolvedCount: run.SolvedCount, LongestStreak: run.LongestStreak, PersonalBest: best, NewPersonalBest: run.SolvedCount > previousBest}
		for _, i := range items {
			r, e := h.resolution(ctx, q, i)
			if e != nil {
				return nil, e
			}
			recap.Items = append(recap.Items, r)
		}
		view.Recap = recap
		return view, nil
	}
	for _, i := range items {
		if !i.AnsweredAt.Valid {
			var question trivia.Question
			if err = json.Unmarshal(i.QuestionPayload, &question); err != nil {
				return nil, err
			}
			view.Question = &triviav1.TriviaQuestion{ItemId: i.ID.String(), Position: i.Position, Clues: question.Clues, PresentedAt: i.PresentedAt.Time.Format(time.RFC3339Nano), Source: i.Source, TargetBand: i.TargetBand, DifficultyLevel: i.DifficultyLevel}
			return view, nil
		}
	}
	if len(items) > 0 {
		view.Resolution, err = h.resolution(ctx, q, items[len(items)-1])
	}
	return view, err
}

func (h *TriviaHandler) resolution(ctx context.Context, q *db.Queries, item *db.TriviaRunItem) (*triviav1.TriviaResolution, error) {
	var question trivia.Question
	if err := json.Unmarshal(item.QuestionPayload, &question); err != nil {
		return nil, err
	}
	var saved bool
	_ = h.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM user_words uw JOIN trivia_runs r ON r.user_id=uw.user_id WHERE r.id=$1 AND uw.lexeme_id=$2)`, item.RunID, item.TargetLexemeID).Scan(&saved)
	return &triviav1.TriviaResolution{ItemId: item.ID.String(), Clues: question.Clues, AnswerEs: question.AnswerES, AnswerEn: question.AnswerEN, Explanation: question.Explanation, ExampleEs: question.ExampleES, ExampleEn: question.ExampleEN, UsageNote: question.UsageNote, Result: item.Result.String, MatchType: item.MatchType.String, SentenceIndex: int32(item.SentenceIndex.Int16), RevealedWordOffset: item.RevealedWordOffset.Int32, Saved: saved}, nil
}

func (h *TriviaHandler) ensureInventory(ctx context.Context, uid pgtype.UUID, language string) {
	count, err := h.db.CountReadyTriviaInventory(ctx, db.CountReadyTriviaInventoryParams{UserID: uid, Language: language})
	if err != nil || count >= 20 {
		return
	}
	requested := int32(20)
	if count == 0 {
		requested = 40
	}
	batch, err := h.db.CreateTriviaGenerationBatch(ctx, db.CreateTriviaGenerationBatchParams{UserID: uid, Language: language, RequestedCount: requested})
	if errors.Is(err, pgx.ErrNoRows) {
		batch = &db.TriviaGenerationBatch{}
		err = h.pool.QueryRow(ctx, `SELECT id,user_id,language,status,requested_count,accepted_count,rejected_count,failure_code,created_at,started_at,completed_at FROM trivia_generation_batches WHERE user_id=$1 AND language=$2 AND status IN ('pending','running')`, uid, language).Scan(&batch.ID, &batch.UserID, &batch.Language, &batch.Status, &batch.RequestedCount, &batch.AcceptedCount, &batch.RejectedCount, &batch.FailureCode, &batch.CreatedAt, &batch.StartedAt, &batch.CompletedAt)
	}
	if err != nil {
		return
	}
	if h.jobs == nil {
		return
	}
	if err = jobs.EnqueueTriviaGeneration(ctx, h.jobs, batch.ID.String(), asynq.Queue("trivia"), asynq.MaxRetry(5), asynq.TaskID("trivia-generation:"+batch.ID.String())); err != nil {
		slog.Warn("trivia: replenish enqueue failed", "batch_id", batch.ID.String(), "err", err)
	}
}

func (h *TriviaHandler) scheduleInventory(uid pgtype.UUID, language string) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		h.ensureInventory(ctx, uid, language)
	}()
}

func outcomeFor(item *db.TriviaRunItem) string {
	switch item.Result.String {
	case "correct":
		return "correct"
	case "no_buzz":
		return "no_buzz"
	default:
		return "wrong"
	}
}

func (h *TriviaHandler) ListTriviaRuns(ctx context.Context, req *connect.Request[triviav1.ListTriviaRunsRequest]) (*connect.Response[triviav1.ListTriviaRunsResponse], error) {
	uid, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	if err = h.requireLanguage(req.Msg.Language); err != nil {
		return nil, err
	}
	since, err := time.Parse(time.RFC3339Nano, req.Msg.Since)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid since"))
	}
	runs, err := h.db.ListTriviaRuns(ctx, db.ListTriviaRunsParams{UserID: uid, Language: req.Msg.Language, Since: pgtype.Timestamptz{Time: since, Valid: true}, Lim: 50})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	best, err := h.db.GetTriviaPersonalBest(ctx, db.GetTriviaPersonalBestParams{UserID: uid, Language: req.Msg.Language})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	resp := &triviav1.ListTriviaRunsResponse{PersonalBest: best}
	for _, r := range runs {
		items, e := h.db.GetTriviaRunItems(ctx, r.ID)
		if e != nil {
			return nil, connect.NewError(connect.CodeInternal, e)
		}
		summary := &triviav1.TriviaRunSummary{RunId: r.ID.String(), CompletedAt: r.CompletedAt.Time.Format(time.RFC3339Nano), SolvedCount: r.SolvedCount}
		for _, i := range items {
			if i.AnsweredAt.Valid {
				summary.History = append(summary.History, outcomeFor(i))
			}
		}
		resp.Runs = append(resp.Runs, summary)
	}
	return connect.NewResponse(resp), nil
}

func (h *TriviaHandler) GetTriviaRun(ctx context.Context, req *connect.Request[triviav1.GetTriviaRunRequest]) (*connect.Response[triviav1.GetTriviaRunResponse], error) {
	uid, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	runID, err := apiutil.ParseUUID(req.Msg.RunId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid run_id"))
	}
	run, err := h.db.GetTriviaRunByID(ctx, db.GetTriviaRunByIDParams{ID: runID, UserID: uid})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("trivia run not found"))
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if run.Status != "completed" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("trivia run is not completed"))
	}
	items, err := h.db.GetTriviaRunItems(ctx, run.ID)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	best, err := h.db.GetTriviaPersonalBest(ctx, db.GetTriviaPersonalBestParams{UserID: run.UserID, Language: run.Language})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	previousSolved, err := h.db.GetPreviousTriviaSolvedCount(ctx, db.GetPreviousTriviaSolvedCountParams{UserID: run.UserID, Language: run.Language, Before: run.CompletedAt})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	detail := &triviav1.TriviaRunDetail{
		RunId: run.ID.String(), Language: run.Language, StartedAt: run.CreatedAt.Time.Format(time.RFC3339Nano),
		CompletedAt: run.CompletedAt.Time.Format(time.RFC3339Nano), SolvedCount: run.SolvedCount, LongestStreak: run.LongestStreak,
		PersonalBest: best, PreviousSolvedCount: previousSolved, NewPersonalBest: run.SolvedCount > previousSolved,
	}
	for _, i := range items {
		if i.AnsweredAt.Valid {
			detail.History = append(detail.History, outcomeFor(i))
		}
		r, e := h.resolution(ctx, h.db, i)
		if e != nil {
			return nil, connect.NewError(connect.CodeInternal, e)
		}
		detail.Items = append(detail.Items, r)
	}
	return connect.NewResponse(&triviav1.GetTriviaRunResponse{Run: detail}), nil
}

func nullUUID(v pgtype.UUID) any {
	if !v.Valid {
		return nil
	}
	return v
}
func nullString(v string) any {
	if v == "" {
		return nil
	}
	return v
}
func wpmBand(w int32) string {
	if w < 160 {
		return "120-159"
	}
	if w < 220 {
		return "160-219"
	}
	return "220-300"
}
