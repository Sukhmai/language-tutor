package api

import (
	"context"
	"encoding/json"
	"errors"
	"math"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/auth"
	practicev1 "github.com/sukhmai/language-tutor/internal/gen/practice/v1"
	"github.com/sukhmai/language-tutor/internal/videopractice"
)

const (
	defaultSetListLimit = 50
	maxSetListLimit     = 100
)

// videoSection is an item's arc section. Sets built since the ten-item
// layout carry it in the prompt; older four-item sets derive it from the
// kind. Mirrors the runner's sectionOf.
func videoSection(kind, promptSection string) string {
	if promptSection != "" {
		return promptSection
	}
	switch kind {
	case "shadow", "dictation":
		return videopractice.SectionWarmup
	case "use":
		return videopractice.SectionProduction
	}
	return videopractice.SectionFocus
}

// videoWordKind reports whether an item practices one word (its token_start),
// as opposed to a line or a question about the whole excerpt.
func videoWordKind(kind string) bool {
	switch kind {
	case "meaning", "recognition", "cloze", "use":
		return true
	}
	return false
}

// videoWordEvent is one video_practice evidence event for a saved word.
// before is the word's mastery after its previous event from any source.
type videoWordEvent struct {
	word      string
	before    float64
	hasBefore bool
	after     float64
}

type videoWordMove struct {
	word     string
	from, to string
}

// foldWordMoves reduces one set's events, ordered by time, to a from→to tier
// per word: the tier before the word's first event in the set and after its
// last. A word with no earlier evidence starts at "new", as in the review
// recap.
func foldWordMoves(events []videoWordEvent) []videoWordMove {
	var out []videoWordMove
	index := map[string]int{}
	for _, e := range events {
		to := tierName(masteryBucket(e.after))
		if i, ok := index[e.word]; ok {
			out[i].to = to
			continue
		}
		from := "new"
		if e.hasBefore {
			from = tierName(masteryBucket(e.before))
		}
		index[e.word] = len(out)
		out = append(out, videoWordMove{word: e.word, from: from, to: to})
	}
	return out
}

func countMoves(moves []videoWordMove) (up, down int32) {
	for _, m := range moves {
		switch {
		case tierRank(m.to) > tierRank(m.from):
			up++
		case tierRank(m.to) < tierRank(m.from):
			down++
		}
	}
	return up, down
}

// arcOutcome maps a latest attempt's nullable correct flag to an arc outcome.
func arcOutcome(correct pgtype.Bool) string {
	if !correct.Valid {
		return ""
	}
	if correct.Bool {
		return "correct"
	}
	return "wrong"
}

func formatUTC(t pgtype.Timestamptz) string {
	if !t.Valid {
		return ""
	}
	return t.Time.UTC().Format("2006-01-02T15:04:05Z")
}

type setFilter struct {
	language string
	textID   string
	setID    pgtype.UUID
	limit    int32
	offset   int32
	// oldest lists oldest first (the rail's sort menu); default newest.
	oldest bool
}

// loadSetSummaries returns the user's sets newest first, with score, arc
// items and tier moves filled in, plus whether another page exists.
func (h *VideoPracticeHandler) loadSetSummaries(ctx context.Context, user pgtype.UUID, f setFilter) ([]*practicev1.SetSummary, bool, error) {
	var textID pgtype.UUID
	if f.textID != "" {
		id, err := parsePracticeID(f.textID)
		if err != nil {
			return nil, false, connect.NewError(connect.CodeInvalidArgument, err)
		}
		textID = id
	}
	limit := f.limit
	if limit <= 0 {
		limit = defaultSetListLimit
	}
	limit = min(limit, maxSetListLimit)
	rows, err := h.pool.Query(ctx, `SELECT s.id::text,COALESCE(NULLIF(th.title,''),'Video practice'),s.status,s.completed_at,s.text_id::text,s.token_start,s.token_end,s.start_millis,s.end_millis,s.created_at,s.excerpt FROM video_practice_sets s JOIN texts t ON t.id=s.text_id JOIN threads th ON th.id=t.thread_id WHERE s.user_id=$1 AND ($2='' OR s.language=$2) AND ($3::uuid IS NULL OR s.text_id=$3) AND ($4::uuid IS NULL OR s.id=$4) ORDER BY CASE WHEN $7 THEN s.created_at END ASC,CASE WHEN $7 THEN s.id END ASC,s.created_at DESC,s.id DESC LIMIT $5 OFFSET $6`, user, f.language, textID, f.setID, limit+1, max(f.offset, 0), f.oldest)
	if err != nil {
		return nil, false, err
	}
	var sets []*practicev1.SetSummary
	byID := map[string]*practicev1.SetSummary{}
	for rows.Next() {
		s := &practicev1.SetSummary{}
		var completed, created pgtype.Timestamptz
		var start, end pgtype.Int4
		if err = rows.Scan(&s.SetId, &s.Title, &s.Status, &completed, &s.TextId, &s.TokenStart, &s.TokenEnd, &start, &end, &created, &s.Excerpt); err != nil {
			rows.Close()
			return nil, false, err
		}
		s.CompletedAt, s.CreatedAt = formatUTC(completed), formatUTC(created)
		if start.Valid && end.Valid {
			s.StartMillis, s.EndMillis, s.HasAudio = start.Int32, end.Int32, true
		}
		sets = append(sets, s)
		byID[s.SetId] = s
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, false, err
	}
	hasMore := len(sets) > int(limit)
	if hasMore {
		sets = sets[:limit]
		byID = map[string]*practicev1.SetSummary{}
		for _, s := range sets {
			byID[s.SetId] = s
		}
	}
	if len(sets) == 0 {
		return sets, false, nil
	}
	ids := make([]string, 0, len(sets))
	for _, s := range sets {
		ids = append(ids, s.SetId)
	}

	rows, err = h.pool.Query(ctx, `SELECT i.set_id::text,i.kind,COALESCE(i.prompt->>'section',''),la.correct FROM video_practice_items i LEFT JOIN LATERAL (SELECT a.correct FROM video_practice_attempts a WHERE a.item_id=i.id ORDER BY a.created_at DESC LIMIT 1) la ON true WHERE i.set_id=ANY($1::uuid[]) AND i.status<>'omitted' ORDER BY i.set_id,i.position`, ids)
	if err != nil {
		return nil, false, err
	}
	for rows.Next() {
		var setID, kind, section string
		var correct pgtype.Bool
		if err = rows.Scan(&setID, &kind, &section, &correct); err != nil {
			rows.Close()
			return nil, false, err
		}
		s := byID[setID]
		outcome := arcOutcome(correct)
		s.Items = append(s.Items, &practicev1.ArcItem{Section: videoSection(kind, section), Outcome: outcome})
		if outcome != "" {
			s.GradedCount++
			if outcome == "correct" {
				s.CorrectCount++
			}
		}
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, false, err
	}

	moves, err := h.loadWordMoves(ctx, ids)
	if err != nil {
		return nil, false, err
	}
	for id, m := range moves {
		byID[id].MovesUp, byID[id].MovesDown = countMoves(m)
	}
	return sets, hasMore, nil
}

// loadWordMoves derives each set's per-word tier changes from evidence
// events, the same LAG(mastery_after) approach as GetPracticeSets. Video
// evidence's source_id is the attempt id.
func (h *VideoPracticeHandler) loadWordMoves(ctx context.Context, setIDs []string) (map[string][]videoWordMove, error) {
	rows, err := h.pool.Query(ctx, `WITH scoped AS (
  SELECT ee.id,i.set_id FROM evidence_events ee
  JOIN video_practice_attempts a ON a.id=ee.source_id
  JOIN video_practice_items i ON i.id=a.item_id
  WHERE ee.source='video_practice' AND i.set_id=ANY($1::uuid[])
), ev AS (
  SELECT ee.id,ee.user_word_id,ee.created_at,ee.mastery_after,
    LAG(ee.mastery_after) OVER (PARTITION BY ee.user_word_id ORDER BY ee.created_at,ee.id) AS mastery_before
  FROM evidence_events ee
  WHERE ee.user_word_id IN (SELECT e.user_word_id FROM evidence_events e JOIN scoped USING (id))
)
SELECT scoped.set_id::text,ev.user_word_id::text,ev.mastery_before,ev.mastery_after
FROM ev JOIN scoped USING (id)
WHERE ev.mastery_after IS NOT NULL
ORDER BY scoped.set_id,ev.created_at,ev.id`, setIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := map[string][]videoWordEvent{}
	for rows.Next() {
		var setID string
		var e videoWordEvent
		var before, after pgtype.Float8
		if err = rows.Scan(&setID, &e.word, &before, &after); err != nil {
			return nil, err
		}
		e.before, e.hasBefore, e.after = before.Float64, before.Valid, after.Float64
		events[setID] = append(events[setID], e)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	out := make(map[string][]videoWordMove, len(events))
	for id, e := range events {
		out[id] = foldWordMoves(e)
	}
	return out, nil
}

func (h *VideoPracticeHandler) ListSets(ctx context.Context, req *connect.Request[practicev1.ListSetsRequest]) (*connect.Response[practicev1.ListSetsResponse], error) {
	user, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	sets, hasMore, err := h.loadSetSummaries(ctx, user, setFilter{language: req.Msg.Language, textID: req.Msg.TextId, limit: req.Msg.Limit, offset: req.Msg.Offset, oldest: req.Msg.Sort == "oldest"})
	if err != nil {
		var ce *connect.Error
		if errors.As(err, &ce) {
			return nil, err
		}
		return nil, practiceErr(err)
	}
	return connect.NewResponse(&practicev1.ListSetsResponse{Sets: sets, HasMore: hasMore}), nil
}

// productionPoints reads a use item's graded points from its evidence
// metadata, or -1.
func productionPoints(metadata []byte) int32 {
	var m struct {
		Points *int32 `json:"points"`
	}
	if len(metadata) == 0 || json.Unmarshal(metadata, &m) != nil || m.Points == nil {
		return -1
	}
	return *m.Points
}

func roundScore(v pgtype.Float8) int32 {
	if !v.Valid {
		return -1
	}
	return int32(math.Round(v.Float64))
}

func (h *VideoPracticeHandler) GetSetRecap(ctx context.Context, req *connect.Request[practicev1.GetSetRecapRequest]) (*connect.Response[practicev1.GetSetRecapResponse], error) {
	user, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	id, err := parsePracticeID(req.Msg.SetId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	out, err := h.setRecap(ctx, user, id)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(out), nil
}

func (h *VideoPracticeHandler) setRecap(ctx context.Context, user, id pgtype.UUID) (*practicev1.GetSetRecapResponse, error) {
	sets, _, err := h.loadSetSummaries(ctx, user, setFilter{setID: id, limit: 1})
	if err != nil {
		return nil, practiceErr(err)
	}
	if len(sets) == 0 {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("not found"))
	}
	out := &practicev1.GetSetRecapResponse{Summary: sets[0], PronScore: -1}
	var textID pgtype.UUID
	var created, completed pgtype.Timestamptz
	err = h.pool.QueryRow(ctx, `SELECT t.thread_id::text,s.text_id,s.excerpt,s.translation,s.created_at,s.completed_at FROM video_practice_sets s JOIN texts t ON t.id=s.text_id WHERE s.id=$1 AND s.user_id=$2`, id, user).Scan(&out.ThreadId, &textID, &out.Excerpt, &out.Translation, &created, &completed)
	if err != nil {
		return nil, practiceErr(err)
	}
	if created.Valid && completed.Valid {
		out.DurationSeconds = int32(completed.Time.Sub(created.Time).Seconds())
	}

	moves, err := h.loadWordMoves(ctx, []string{out.Summary.SetId})
	if err != nil {
		return nil, practiceErr(err)
	}
	moveByWord := map[string]videoWordMove{}
	for _, m := range moves[out.Summary.SetId] {
		moveByWord[m.word] = m
	}

	// Answers are revealed on the recap exactly as GetSet reveals them: once
	// an item is completed or the set is no longer active.
	rows, err := h.pool.Query(ctx, `SELECT i.id::text,i.position,i.kind,COALESCE(i.prompt->>'section',''),i.prompt::text,
  CASE WHEN i.completed_at IS NOT NULL OR s.status<>'active' THEN i.answer::text ELSE '' END,
  COALESCE(la.response::text,''),COALESCE(la.status,''),la.correct,COALESCE(la.feedback,''),
  i.token_start,i.token_end,COALESCE(tm.start_millis,-1),COALESCE(tt.lemma,''),COALESCE(tt.surface,''),COALESCE(i.user_word_id::text,''),
  pa.pron_score,ee.metadata,
  COALESCE(NULLIF(tt.translation,''),ls.translation,''),uw.created_at>=s.created_at AND uw.created_at<=COALESCE(s.completed_at,now())
FROM video_practice_items i
JOIN video_practice_sets s ON s.id=i.set_id
LEFT JOIN LATERAL (SELECT a.id,a.response,a.status,a.correct,a.feedback FROM video_practice_attempts a WHERE a.item_id=i.id ORDER BY a.created_at DESC LIMIT 1) la ON true
LEFT JOIN text_tokens tt ON tt.text_id=s.text_id AND tt.position=i.token_start
LEFT JOIN lexeme_senses ls ON ls.id=tt.lexeme_sense_id
LEFT JOIN LATERAL (SELECT MIN(a.start_millis) AS start_millis FROM text_tokens r JOIN text_token_audio_timings a ON a.text_token_id=r.id WHERE r.text_id=s.text_id AND r.position BETWEEN i.token_start AND i.token_end) tm ON true
LEFT JOIN user_words uw ON uw.id=i.user_word_id
LEFT JOIN pronunciation_attempts pa ON i.kind='shadow' AND pa.user_id=s.user_id AND pa.id::text=la.response->>'shadow_attempt_id'
LEFT JOIN LATERAL (SELECT e.metadata FROM evidence_events e WHERE i.kind='use' AND e.source='video_practice' AND e.source_id=la.id ORDER BY e.created_at DESC LIMIT 1) ee ON true
WHERE i.set_id=$1 AND s.user_id=$2 AND i.status<>'omitted'
ORDER BY i.position`, id, user)
	if err != nil {
		return nil, practiceErr(err)
	}
	defer rows.Close()
	seenWords := map[string]bool{}
	for rows.Next() {
		item := &practicev1.RecapItem{}
		var section, gloss string
		var correct pgtype.Bool
		var pron pgtype.Float8
		var metadata []byte
		var newlySaved pgtype.Bool
		if err = rows.Scan(&item.Id, &item.Position, &item.Kind, &section, &item.PromptJson, &item.AnswerJson, &item.ResponseJson, &item.AttemptStatus, &correct, &item.Feedback, &item.TokenStart, &item.TokenEnd, &item.StartMillis, &item.Lemma, &item.Surface, &item.UserWordId, &pron, &metadata, &gloss, &newlySaved); err != nil {
			return nil, practiceErr(err)
		}
		item.Section = videoSection(item.Kind, section)
		item.Correct = correct.Valid && correct.Bool
		item.PronScore = roundScore(pron)
		item.ProductionPoints = -1
		if item.Kind == "use" {
			item.ProductionPoints = productionPoints(metadata)
		}
		if !videoWordKind(item.Kind) {
			item.Lemma, item.Surface = "", "" // line and question items span the excerpt
		}
		if m, ok := moveByWord[item.UserWordId]; ok {
			item.StrengthFrom, item.StrengthTo = m.from, m.to
		}
		if item.PronScore > out.PronScore {
			out.PronScore = item.PronScore
		}
		out.Items = append(out.Items, item)

		if item.UserWordId != "" && item.Lemma != "" && !seenWords[item.UserWordId] {
			seenWords[item.UserWordId] = true
			word := &practicev1.RecapWord{Lemma: item.Lemma, Gloss: gloss, StrengthFrom: item.StrengthFrom, StrengthTo: item.StrengthTo, NewlySaved: newlySaved.Valid && newlySaved.Bool, TokenStart: item.TokenStart, Surface: item.Surface}
			out.Words = append(out.Words, word)
		}
	}
	if err = rows.Err(); err != nil {
		return nil, practiceErr(err)
	}

	if out.PronScore >= 0 {
		var prev pgtype.Float8
		err = h.pool.QueryRow(ctx, `SELECT pa.pron_score FROM video_practice_attempts a
JOIN video_practice_items i ON i.id=a.item_id
JOIN video_practice_sets s ON s.id=i.set_id
JOIN pronunciation_attempts pa ON pa.id::text=a.response->>'shadow_attempt_id' AND pa.user_id=s.user_id
WHERE s.user_id=$1 AND s.id<>$2 AND i.kind='shadow' AND a.created_at<$3 AND pa.pron_score IS NOT NULL
ORDER BY a.created_at DESC LIMIT 1`, user, id, created).Scan(&prev)
		if err == nil && prev.Valid {
			out.PronDelta = out.PronScore - roundScore(prev)
		}
	}

	out.NextExcerpt, err = h.nextExcerpt(ctx, user, textID, out.Summary)
	if err != nil {
		return nil, practiceErr(err)
	}
	if out.Roster, err = rosterProto(ctx, h.pool, id); err != nil {
		return nil, practiceErr(err)
	}
	return out, nil
}

// nextExcerpt is the first suggested excerpt on the video, in time order,
// that has no completed set and isn't the current one.
func (h *VideoPracticeHandler) nextExcerpt(ctx context.Context, user, textID pgtype.UUID, current *practicev1.SetSummary) (*practicev1.Excerpt, error) {
	all, _, _, err := h.loadCandidates(ctx, user, textID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil // the text is no longer an analyzed video
	}
	if err != nil {
		return nil, err
	}
	selected, _ := videopractice.Suggestions(all)
	type span struct{ start, end int32 }
	done := map[span]bool{{current.TokenStart, current.TokenEnd}: true}
	rows, err := h.pool.Query(ctx, `SELECT token_start,token_end FROM video_practice_sets WHERE user_id=$1 AND text_id=$2 AND status='completed'`, user, textID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var s span
		if err = rows.Scan(&s.start, &s.end); err != nil {
			return nil, err
		}
		done[s] = true
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	var next *videopractice.Candidate
	for i := range selected {
		c := &selected[i]
		if done[span{c.TokenStart, c.TokenEnd}] {
			continue
		}
		if next == nil || c.TokenStart < next.TokenStart {
			next = c
		}
	}
	if next == nil {
		return nil, nil
	}
	return excerptProto(*next), nil
}
