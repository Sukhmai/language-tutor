package api

import (
	"context"
	"errors"
	"sort"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/auth"
	"github.com/sukhmai/language-tutor/internal/db"
	practicev1 "github.com/sukhmai/language-tutor/internal/gen/practice/v1"
	"github.com/sukhmai/language-tutor/internal/videopractice"
)

// Adaptive sets (videopractice/schedule.go): the roster is fixed at
// BeginSet, and each answer to a word item moves that word on its ladder and
// queues the next word item. Only one unanswered word item exists at a
// time, so the queue can react to every answer.

type videoSet struct {
	id, textID pgtype.UUID
	language   string
	status     string
	adaptive   bool
	begun      bool
	excerpt    videopractice.Candidate
}

func loadVideoSet(ctx context.Context, q db.DBTX, user, setID pgtype.UUID, lock bool) (videoSet, error) {
	query := `SELECT id,text_id,language,status,adaptive,begun_at IS NOT NULL,token_start,token_end,start_millis,end_millis,excerpt,translation FROM video_practice_sets WHERE id=$1 AND user_id=$2`
	if lock {
		query += ` FOR UPDATE`
	}
	var s videoSet
	var start, end pgtype.Int4
	err := q.QueryRow(ctx, query, setID, user).Scan(&s.id, &s.textID, &s.language, &s.status, &s.adaptive, &s.begun, &s.excerpt.TokenStart, &s.excerpt.TokenEnd, &start, &end, &s.excerpt.Text, &s.excerpt.Translation)
	if start.Valid && end.Valid {
		s.excerpt.HasAudio = true
		s.excerpt.StartMS = int(start.Int32)
		s.excerpt.EndMS = int(end.Int32)
	}
	return s, err
}

func loadRoster(ctx context.Context, q db.DBTX, setID pgtype.UUID) ([]videopractice.RosterWord, error) {
	rows, err := q.Query(ctx, `SELECT user_word_id::text,token_position,role,ladder,start_rung,rung,misses,COALESCE(last_position,-1),COALESCE(last_correct,false),status FROM video_practice_set_words WHERE set_id=$1 ORDER BY roster_position FOR UPDATE`, setID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []videopractice.RosterWord
	for rows.Next() {
		var w videopractice.RosterWord
		var start, rung, misses int32
		if err = rows.Scan(&w.UserWordID, &w.Position, &w.Role, &w.Ladder, &start, &rung, &misses, &w.LastPosition, &w.LastCorrect, &w.Status); err != nil {
			return nil, err
		}
		w.StartRung, w.Rung, w.Misses = int(start), int(rung), int(misses)
		out = append(out, w)
	}
	return out, rows.Err()
}

func saveRosterWord(ctx context.Context, q db.DBTX, setID pgtype.UUID, w videopractice.RosterWord) error {
	_, err := q.Exec(ctx, `UPDATE video_practice_set_words SET ladder=$3,rung=$4,misses=$5,last_position=$6,last_correct=$7,status=$8,finished_at=CASE WHEN $8<>'active' THEN COALESCE(finished_at,now()) END WHERE set_id=$1 AND user_word_id=$2`,
		setID, w.UserWordID, w.Ladder, w.Rung, w.Misses,
		pgtype.Int4{Int32: w.LastPosition, Valid: w.LastPosition >= 0},
		pgtype.Bool{Bool: w.LastCorrect, Valid: w.LastPosition >= 0}, w.Status)
	return err
}

func insertVideoItem(ctx context.Context, q db.DBTX, setID pgtype.UUID, position int32, item videopractice.PlannedItem, word pgtype.UUID) error {
	_, err := q.Exec(ctx, `INSERT INTO video_practice_items(set_id,position,kind,prompt,answer,user_word_id,token_start,token_end,status) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, setID, position, item.Kind, jsonValue(item.Prompt), jsonValue(item.Answer), word, item.TokenStart, item.TokenEnd, item.Status)
	return err
}

// insertAdaptiveAnchors writes an adaptive set's items that exist from the
// start: the dictation at position 0 and the closing items from
// TailPosition, leaving 1..TailPosition-1 for word items.
func insertAdaptiveAnchors(ctx context.Context, q db.DBTX, setID pgtype.UUID, in videopractice.PlanInput) (int, error) {
	head, tail := videopractice.Anchors(in)
	for i, item := range head {
		if err := insertVideoItem(ctx, q, setID, int32(i), item, pgtype.UUID{}); err != nil {
			return 0, err
		}
	}
	for i, item := range tail {
		if err := insertVideoItem(ctx, q, setID, int32(videopractice.TailPosition+i), item, pgtype.UUID{}); err != nil {
			return 0, err
		}
	}
	return len(head) + len(tail), nil
}

// queueNextWordItem creates the next word item unless one is already waiting
// to be answered. When the card cap is reached, words still climbing are
// left unfinished. Must run in the transaction that recorded the answer,
// before the set's completion check.
func queueNextWordItem(ctx context.Context, tx pgx.Tx, user pgtype.UUID, set videoSet) error {
	var waiting bool
	var cards int
	var last int32
	err := tx.QueryRow(ctx, `SELECT COALESCE(bool_or(completed_at IS NULL AND status='ready'),false),count(*),COALESCE(max(position),0) FROM video_practice_items WHERE set_id=$1 AND position BETWEEN 1 AND $2`, set.id, videopractice.TailPosition-1).Scan(&waiting, &cards, &last)
	if err != nil || waiting {
		return err
	}
	roster, err := loadRoster(ctx, tx, set.id)
	if err != nil {
		return err
	}
	if cards >= videopractice.MaxWordCards {
		_, err = tx.Exec(ctx, `UPDATE video_practice_set_words SET status='unfinished',finished_at=now() WHERE set_id=$1 AND status='active'`, set.id)
		return err
	}
	var in *videopractice.PlanInput
	for {
		i := videopractice.PickNext(roster)
		if i < 0 {
			return nil
		}
		if in == nil {
			loaded, _, err := loadPlanInput(ctx, tx, user, set.textID, set.id, set.language, set.excerpt)
			if err != nil {
				return err
			}
			in = &loaded
		}
		w := &roster[i]
		item, ok := videopractice.WordItem(*in, w)
		if !ok {
			// The word's token no longer yields an item (its analysis
			// changed); leave it rather than stall the set.
			w.Status = videopractice.WordUnfinished
			if err = saveRosterWord(ctx, tx, set.id, *w); err != nil {
				return err
			}
			continue
		}
		var word pgtype.UUID
		if err = word.Scan(w.UserWordID); err != nil {
			return err
		}
		w.LastPosition = last + 1
		if err = insertVideoItem(ctx, tx, set.id, w.LastPosition, item, word); err != nil {
			return err
		}
		return saveRosterWord(ctx, tx, set.id, *w)
	}
}

// queueNext loads the set and queues its next word item.
func (h *VideoPracticeHandler) queueNext(ctx context.Context, tx pgx.Tx, user, setID pgtype.UUID) error {
	set, err := loadVideoSet(ctx, tx, user, setID, false)
	if err != nil {
		return err
	}
	return queueNextWordItem(ctx, tx, user, set)
}

// recordRosterAnswer moves the answered word on its ladder. Items whose
// word left the roster (unsaved mid-set) are ignored.
func recordRosterAnswer(ctx context.Context, tx pgx.Tx, setID, userWord pgtype.UUID, correct bool) error {
	roster, err := loadRoster(ctx, tx, setID)
	if err != nil {
		return err
	}
	useOpen := !videopractice.UseTaken(roster)
	for i := range roster {
		if roster[i].UserWordID == userWord.String() && roster[i].Status == videopractice.WordActive {
			roster[i].Record(correct, useOpen)
			return saveRosterWord(ctx, tx, setID, roster[i])
		}
	}
	return nil
}

// BeginSet fixes an adaptive set's roster from the listen-first screen and
// queues its first word item. Calling it again is a no-op.
func (h *VideoPracticeHandler) BeginSet(ctx context.Context, req *connect.Request[practicev1.BeginSetRequest]) (*connect.Response[practicev1.BeginSetResponse], error) {
	user, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	setID, err := parsePracticeID(req.Msg.SetId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return nil, practiceErr(err)
	}
	defer tx.Rollback(ctx)
	set, err := loadVideoSet(ctx, tx, user, setID, true)
	if err != nil {
		return nil, practiceErr(err)
	}
	if !set.adaptive || set.status != "active" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("set cannot be begun"))
	}
	if set.begun {
		return connect.NewResponse(&practicev1.BeginSetResponse{}), nil
	}
	in, _, err := loadPlanInput(ctx, tx, user, set.textID, set.id, set.language, set.excerpt)
	if err != nil {
		return nil, practiceErr(err)
	}
	roster := videopractice.BuildRoster(in, req.Msg.NewPositions, req.Msg.ReviewPositions)
	newCount := 0
	for i, w := range roster {
		if w.Role == videopractice.RoleNew {
			newCount++
		}
		if _, err = tx.Exec(ctx, `INSERT INTO video_practice_set_words(set_id,user_word_id,roster_position,token_position,role,ladder,start_rung,rung) VALUES($1,$2,$3,$4,$5,$6,$7,$7)`, setID, w.UserWordID, i, w.Position, w.Role, w.Ladder, w.StartRung); err != nil {
			return nil, practiceErr(err)
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE video_practice_sets SET begun_at=now() WHERE id=$1`, setID); err != nil {
		return nil, practiceErr(err)
	}
	if err = queueNextWordItem(ctx, tx, user, set); err != nil {
		return nil, practiceErr(err)
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, practiceErr(err)
	}
	h.analytics.Capture(user.String(), "practice set begun", map[string]any{"language": set.language, "source": "youtube", "set_id": setID.String(), "new_words": newCount, "review_words": len(roster) - newCount})
	return connect.NewResponse(&practicev1.BeginSetResponse{}), nil
}

// rosterProto is a set's roster for display, in roster order. Lemma and
// gloss come from the learner's saved word, surface from the excerpt.
func rosterProto(ctx context.Context, q db.DBTX, setID pgtype.UUID) ([]*practicev1.RosterWord, error) {
	rows, err := q.Query(ctx, `SELECT sw.user_word_id::text,uw.lemma,COALESCE(t.surface,uw.lemma),sw.token_position,sw.role,sw.ladder,sw.start_rung,sw.rung,sw.misses,sw.status,uw.translation
FROM video_practice_set_words sw
JOIN video_practice_sets s ON s.id=sw.set_id
JOIN user_words uw ON uw.id=sw.user_word_id
LEFT JOIN text_tokens t ON t.text_id=s.text_id AND t.position=sw.token_position
WHERE sw.set_id=$1 ORDER BY sw.roster_position`, setID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*practicev1.RosterWord
	for rows.Next() {
		w := &practicev1.RosterWord{}
		if err = rows.Scan(&w.UserWordId, &w.Lemma, &w.Surface, &w.TokenPosition, &w.Role, &w.Ladder, &w.StartRung, &w.Rung, &w.Misses, &w.Status, &w.Gloss); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// reviewCandidatesProto suggests the excerpt's saved words for review on
// the listen-first screen, in passage order.
func reviewCandidatesProto(ctx context.Context, q db.DBTX, user pgtype.UUID, set videoSet) ([]*practicev1.RosterWord, error) {
	in, _, err := loadPlanInput(ctx, q, user, set.textID, set.id, set.language, set.excerpt)
	if err != nil {
		return nil, err
	}
	words := videopractice.ReviewCandidates(in, nil)
	var out []*practicev1.RosterWord
	for _, w := range words {
		out = append(out, &practicev1.RosterWord{UserWordId: w.UserWordID, Lemma: w.Lemma, Surface: w.Surface, TokenPosition: w.Position, Role: videopractice.RoleReview, Status: videopractice.WordActive, Gloss: w.Translation})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TokenPosition < out[j].TokenPosition })
	return out, nil
}
