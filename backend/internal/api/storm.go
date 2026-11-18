package api

import (
	"context"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/sukhmai/language-tutor/internal/auth"
	"github.com/sukhmai/language-tutor/internal/db"
	practicev1 "github.com/sukhmai/language-tutor/internal/gen/practice/v1"
	"github.com/sukhmai/language-tutor/internal/languages"
	"github.com/sukhmai/language-tutor/internal/learner"
	"github.com/sukhmai/language-tutor/internal/mastery"
	"github.com/sukhmai/language-tutor/internal/storm"
	"github.com/sukhmai/language-tutor/internal/vocab"
)

// stormPools caches each language pair's word pool for the process lifetime.
var stormPools storm.PoolCache

func (h *VideoPracticeHandler) StartStorm(ctx context.Context, req *connect.Request[practicev1.StartStormRequest]) (*connect.Response[practicev1.StartStormResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	q := db.New(h.pool)
	language := req.Msg.Language
	// Word Storm is played solo, mostly by people who never touch the rest of
	// the app, so it always glosses in English rather than the stored native
	// language. English-source runs are not offered.
	const target = "en"
	if !languages.IsSupported(language, target) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("unsupported language"))
	}
	pool, err := stormPools.Get(language, target, func() ([]storm.Word, error) {
		rows, err := q.ListStormPool(ctx, db.ListStormPoolParams{Language: language, TargetLanguage: target})
		if err != nil {
			return nil, err
		}
		words := make([]storm.Word, len(rows))
		for i, r := range rows {
			words[i] = storm.Word{Lemma: r.Lemma, POS: r.Pos, Rank: r.Rank, Senses: r.Senses}
		}
		return storm.FilterTypable(words), nil
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if len(pool) == 0 {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("no storm words for this language"))
	}

	words := storm.Pick(pool, storm.RunLength, stormParams(req.Msg), rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64())))
	wordsJSON, err := json.Marshal(words)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	runID, err := q.InsertStormRun(ctx, db.InsertStormRunParams{
		UserID: userID, Language: language, TargetLanguage: target, Words: wordsJSON,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	// Link back to the learner's own words where they have them. A failed
	// lookup only costs the recap its links, so it never fails the start.
	lemmas := make([]string, len(words))
	for i, w := range words {
		lemmas[i] = w.Lemma
	}
	userWords := map[string]string{}
	if rows, err := q.ListStormUserWords(ctx, db.ListStormUserWordsParams{
		UserID: userID, Language: language, Lemmas: lemmas,
	}); err == nil {
		for _, r := range rows {
			userWords[r.Lemma] = r.ID.String()
		}
	}

	resp := &practicev1.StartStormResponse{RunId: runID.String(), Words: make([]*practicev1.StormWord, len(words))}
	for i, w := range words {
		resp.Words[i] = &practicev1.StormWord{
			Lemma: w.Lemma, Pos: w.POS, Rank: w.Rank, Senses: w.Senses, UserWordId: userWords[w.Lemma],
		}
	}
	return connect.NewResponse(resp), nil
}

// stormParams turns the request's stored level and optional tuning into ramp
// params. The client is untrusted, so storm.Params.Clamped has the last word.
func stormParams(req *practicev1.StartStormRequest) storm.Params {
	p := storm.DefaultParams()
	p.LevelRank = req.LevelRank
	if t := req.Tuning; t != nil {
		p.PlateauOffset = t.PlateauOffset
		p.WarmupWords = int(t.WarmupWords)
		p.StartRank = t.StartRank
		p.Jitter = t.Jitter
	}
	return p.Clamped()
}

func (h *VideoPracticeHandler) FinishStorm(ctx context.Context, req *connect.Request[practicev1.FinishStormRequest]) (*connect.Response[practicev1.FinishStormResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	runID, err := parsePracticeID(req.Msg.RunId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	location, err := stormLocation(req.Msg.Timezone)
	if err != nil {
		return nil, err
	}
	q := db.New(h.pool)
	run, err := q.GetStormRunForUser(ctx, db.GetStormRunForUserParams{ID: runID, UserID: userID})
	if err != nil {
		return nil, practiceErr(err)
	}
	if run.FinishedAt.Valid {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("run already finished"))
	}
	var words []storm.Word
	if err := json.Unmarshal(run.Words, &words); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	// The client grades (it has every sense and must answer instantly); the
	// server only checks the results walk the run's own word list in order.
	results := req.Msg.Results
	if len(results) > len(words) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("more results than words"))
	}
	score, streak, bestStreak := 0, 0, 0
	for i, r := range results {
		if r.Lemma != words[i].Lemma {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("results do not match the run"))
		}
		if r.Ok {
			score++
			streak++
			bestStreak = max(bestStreak, streak)
		} else {
			streak = 0
		}
	}
	resultsJSON, err := json.Marshal(results)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	// Highscores before this run; the run itself falls inside every window.
	previous, err := h.stormHighscores(ctx, q, userID, run.Language, location, runID)
	if err != nil {
		return nil, err
	}
	gloss, err := glossLanguageFor(ctx, q, userID, run.Language)
	if err != nil {
		return nil, err
	}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	qtx := q.WithTx(tx)
	n, err := qtx.FinishStormRun(ctx, db.FinishStormRunParams{
		Score:      pgtype.Int4{Int32: int32(score), Valid: true},
		BestStreak: pgtype.Int4{Int32: int32(bestStreak), Valid: true},
		Answered:   pgtype.Int4{Int32: int32(len(results)), Valid: true},
		Results:    resultsJSON,
		ID:         runID,
		UserID:     userID,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if n == 0 {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("run already finished"))
	}
	// The finished_at guard above makes this run's evidence write-once.
	userWordIDs, err := recordStormEvidence(ctx, qtx, userID, runID, run.Language, gloss, results)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	s := int32(score)
	current := &practicev1.StormHighscores{
		AllTime: max(previous.AllTime, s),
		Month:   max(previous.Month, s),
		Week:    max(previous.Week, s),
		Today:   max(previous.Today, s),
	}
	return connect.NewResponse(&practicev1.FinishStormResponse{
		Score: s, BestStreak: int32(bestStreak), Previous: previous, Highscores: current,
		UserWordIds: userWordIDs,
	}), nil
}

// Every storm answer is evidence about the learner, but a timed guess is
// weak evidence: it is recorded at a fifth of a deliberate review's weight.
// Typing the meaning of a shown word is the same exercise as scheduled
// review's typed recognition, so it lands on the same skill.
const (
	stormEvidenceWeight = 0.2
	stormEvidenceSkill  = mastery.SkillCuedRecall
)

// recordStormEvidence saves each answered word (skips included: "don't know"
// is a miss) into the learner's vocab and records the answer against it.
// Lemmas with no lexeme are skipped; the pool is drawn from lexemes, so that
// only happens if the dictionary changed under a running game.
func recordStormEvidence(ctx context.Context, q *db.Queries, userID, runID pgtype.UUID, language, gloss string, results []*practicev1.StormResult) (map[string]string, error) {
	ids := map[string]string{}
	if len(results) == 0 {
		return ids, nil
	}
	lemmas := make([]string, len(results))
	for i, r := range results {
		lemmas[i] = r.Lemma
	}
	rows, err := q.ListStormLexemes(ctx, db.ListStormLexemesParams{Language: language, Lemmas: lemmas})
	if err != nil {
		return nil, err
	}
	lexemes := make(map[string]pgtype.UUID, len(rows))
	for _, r := range rows {
		lexemes[r.Lemma] = r.ID
	}
	for i, r := range results {
		lexeme, ok := lexemes[r.Lemma]
		if !ok {
			continue
		}
		word, err := vocab.EnsureSavedLexeme(ctx, q, userID, lexeme, pgtype.UUID{}, gloss)
		if err != nil {
			return nil, err
		}
		ids[r.Lemma] = uuidString(word.ID)
		outcome := 0.0
		if r.Ok {
			outcome = 1
		}
		var latency pgtype.Int4
		if r.Ms > 0 {
			latency = pgtype.Int4{Int32: r.Ms, Valid: true}
		}
		if _, err := learner.Record(ctx, q, learner.Evidence{
			UserID: userID, UserWordID: word.ID, SourceID: runID,
			Skill: stormEvidenceSkill, Source: mastery.SourceStorm,
			Outcome: outcome, Weight: stormEvidenceWeight, LatencyMs: latency,
			Metadata:        jsonValue(map[string]any{"kind": "storm", "index": i, "skipped": !r.Ok && r.Attempt == ""}),
			SubmittedAnswer: cappedSubmittedAnswer(r.Attempt),
		}); err != nil {
			return nil, err
		}
	}
	return ids, nil
}

func (h *VideoPracticeHandler) GetStormHighscores(ctx context.Context, req *connect.Request[practicev1.GetStormHighscoresRequest]) (*connect.Response[practicev1.GetStormHighscoresResponse], error) {
	userID, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	location, err := stormLocation(req.Msg.Timezone)
	if err != nil {
		return nil, err
	}
	// A valid all-zero UUID matches no run, so nothing is excluded.
	scores, err := h.stormHighscores(ctx, db.New(h.pool), userID, req.Msg.Language, location, pgtype.UUID{Valid: true})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&practicev1.GetStormHighscoresResponse{Highscores: scores}), nil
}

func (h *VideoPracticeHandler) stormHighscores(ctx context.Context, q *db.Queries, userID pgtype.UUID, language string, location *time.Location, exclude pgtype.UUID) (*practicev1.StormHighscores, error) {
	day, week, month := stormBounds(time.Now().In(location))
	row, err := q.GetStormHighscores(ctx, db.GetStormHighscoresParams{
		MonthStart:   pgtype.Timestamptz{Time: month, Valid: true},
		WeekStart:    pgtype.Timestamptz{Time: week, Valid: true},
		DayStart:     pgtype.Timestamptz{Time: day, Valid: true},
		UserID:       userID,
		Language:     language,
		ExcludeRunID: exclude,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return &practicev1.StormHighscores{AllTime: row.AllTime, Month: row.Month, Week: row.Week, Today: row.Today}, nil
}

func stormLocation(timezone string) (*time.Location, error) {
	if timezone == "" {
		timezone = "UTC"
	}
	location, err := time.LoadLocation(timezone)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid timezone"))
	}
	return location, nil
}

// stormBounds returns local midnight today, Monday's midnight this week and
// the first of this month, all in now's location.
func stormBounds(now time.Time) (day, week, month time.Time) {
	day = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	week = mondayOf(now)
	month = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	return day, week, month
}
