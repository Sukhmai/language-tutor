package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	practicev1 "github.com/sukhmai/language-tutor/internal/gen/practice/v1"
	"github.com/sukhmai/language-tutor/internal/gen/practice/v1/practicev1connect"
	"github.com/sukhmai/language-tutor/internal/jobs"
	"github.com/sukhmai/language-tutor/internal/mastery"
	"github.com/sukhmai/language-tutor/internal/review"
	"github.com/sukhmai/language-tutor/internal/videopractice"
	"github.com/sukhmai/language-tutor/internal/vocab"
)

type VideoPracticeHandler struct {
	pool      *pgxpool.Pool
	jobs      *asynq.Client
	analytics *analytics.Client
}

var _ practicev1connect.PracticeServiceHandler = (*VideoPracticeHandler)(nil)

func parsePracticeID(s string) (pgtype.UUID, error) {
	if s == "" {
		return pgtype.UUID{}, errors.New("id required")
	}
	return apiutil.ParseUUID(s)
}
func practiceErr(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return connect.NewError(connect.CodeNotFound, errors.New("not found"))
	}
	return connect.NewError(connect.CodeInternal, err)
}
func excerptProto(c videopractice.Candidate) *practicev1.Excerpt {
	return &practicev1.Excerpt{TokenStart: c.TokenStart, TokenEnd: c.TokenEnd, StartMillis: int32(c.StartMS), EndMillis: int32(c.EndMS), Text: c.Text, HasAudio: c.HasAudio, Score: int32(c.Score)}
}

func (h *VideoPracticeHandler) loadPlannedExcerpts(ctx context.Context, userID, textID pgtype.UUID) ([]videopractice.Candidate, string, string, error) {
	var language, target string
	var planned bool
	err := h.pool.QueryRow(ctx, `SELECT language,target_language,excerpts_planned_at IS NOT NULL FROM texts WHERE id=$1 AND user_id=$2 AND source='youtube' AND analyzed_at IS NOT NULL`, textID, userID).Scan(&language, &target, &planned)
	if err != nil {
		return nil, "", "", err
	}
	if !planned {
		return nil, language, target, nil
	}
	rows, err := db.New(h.pool).ListVideoExcerpts(ctx, textID)
	if err != nil {
		return nil, "", "", err
	}
	return videopractice.FromRows(rows), language, target, nil
}
func (h *VideoPracticeHandler) SuggestExcerpts(ctx context.Context, req *connect.Request[practicev1.SuggestExcerptsRequest]) (*connect.Response[practicev1.SuggestExcerptsResponse], error) {
	user, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	id, err := parsePracticeID(req.Msg.TextId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	all, language, _, err := h.loadPlannedExcerpts(ctx, user, id)
	if err != nil {
		return nil, practiceErr(err)
	}
	out := &practicev1.SuggestExcerptsResponse{}
	for _, c := range all {
		out.Suggestions = append(out.Suggestions, excerptProto(c))
	}
	h.analytics.Capture(user.String(), "practice offer viewed", map[string]any{"language": language, "source": "youtube", "suggestion_count": len(all), "audio_available": len(all) > 0 && all[0].HasAudio})
	return connect.NewResponse(out), nil
}
func (h *VideoPracticeHandler) InspectWord(ctx context.Context, req *connect.Request[practicev1.InspectWordRequest]) (*connect.Response[practicev1.InspectWordResponse], error) {
	user, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	id, err := parsePracticeID(req.Msg.TextId)
	if err != nil || req.Msg.TokenPosition < 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid text or token"))
	}
	ct, err := h.pool.Exec(ctx, `INSERT INTO video_word_inspections(user_id,text_id,token_position) SELECT $1,t.text_id,t.position FROM text_tokens t JOIN texts x ON x.id=t.text_id WHERE t.text_id=$2 AND t.position=$3 AND x.user_id=$1 ON CONFLICT DO NOTHING`, user, id, req.Msg.TokenPosition)
	if err != nil {
		return nil, practiceErr(err)
	}
	if ct.RowsAffected() == 0 {
		var ok bool
		err = h.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM text_tokens t JOIN texts x ON x.id=t.text_id WHERE t.text_id=$1 AND t.position=$2 AND x.user_id=$3)`, id, req.Msg.TokenPosition, user).Scan(&ok)
		if err != nil {
			return nil, practiceErr(err)
		}
		if !ok {
			return nil, connect.NewError(connect.CodeNotFound, errors.New("token not found"))
		}
	}
	return connect.NewResponse(&practicev1.InspectWordResponse{}), nil
}
func jsonValue(v any) []byte { b, _ := json.Marshal(v); return b }
func (h *VideoPracticeHandler) StartSet(ctx context.Context, req *connect.Request[practicev1.StartSetRequest]) (*connect.Response[practicev1.StartSetResponse], error) {
	user, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	textID, err := parsePracticeID(req.Msg.TextId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	all, language, target, err := h.loadPlannedExcerpts(ctx, user, textID)
	if err != nil {
		return nil, practiceErr(err)
	}
	var chosen *videopractice.Candidate
	for i := range all {
		if all[i].TokenStart == req.Msg.TokenStart && all[i].TokenEnd == req.Msg.TokenEnd {
			chosen = &all[i]
			break
		}
	}
	if chosen == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("excerpt is not a valid sentence range"))
	}
	var activeID pgtype.UUID
	if e := h.pool.QueryRow(ctx, `SELECT id FROM video_practice_sets WHERE user_id=$1 AND text_id=$2 AND token_start=$3 AND token_end=$4 AND status='active'`, user, textID, chosen.TokenStart, chosen.TokenEnd).Scan(&activeID); e == nil {
		return connect.NewResponse(&practicev1.StartSetResponse{SetId: activeID.String()}), nil
	}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return nil, practiceErr(err)
	}
	defer tx.Rollback(ctx)
	var setID pgtype.UUID
	err = tx.QueryRow(ctx, `INSERT INTO video_practice_sets(user_id,text_id,language,target_language,token_start,token_end,start_millis,end_millis,excerpt,translation,adaptive) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,true) ON CONFLICT (user_id,text_id,token_start,token_end) WHERE status='active' DO NOTHING RETURNING id`, user, textID, language, target, chosen.TokenStart, chosen.TokenEnd, nullableMS(chosen.HasAudio, chosen.StartMS), nullableMS(chosen.HasAudio, chosen.EndMS), chosen.Text, chosen.Translation).Scan(&setID)
	if errors.Is(err, pgx.ErrNoRows) {
		_ = tx.Rollback(ctx)
		if e := h.pool.QueryRow(ctx, `SELECT id FROM video_practice_sets WHERE user_id=$1 AND text_id=$2 AND token_start=$3 AND token_end=$4 AND status='active'`, user, textID, chosen.TokenStart, chosen.TokenEnd).Scan(&activeID); e == nil {
			return connect.NewResponse(&practicev1.StartSetResponse{SetId: activeID.String()}), nil
		}
	}
	if err != nil {
		return nil, practiceErr(err)
	}
	// A set starts with only its line and question items; word items are
	// created from the roster BeginSet fixes. Prompts are copied into JSON
	// with their target answer, which GetSet withholds until answered.
	in, _, err := loadPlanInput(ctx, tx, user, textID, setID, language, *chosen)
	if err != nil {
		return nil, practiceErr(err)
	}
	position, err := insertAdaptiveAnchors(ctx, tx, setID, in)
	if err != nil {
		return nil, practiceErr(err)
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, practiceErr(err)
	}
	h.analytics.Capture(user.String(), "practice set started", map[string]any{"language": language, "source": "youtube", "set_id": setID.String(), "audio_available": chosen.HasAudio, "item_count": position})
	if h.jobs != nil {
		if e := jobs.Enqueue(ctx, h.jobs, jobs.TypeGeneratePracticeQuestion, setID.String(), asynq.MaxRetry(2)); e != nil {
			_, _ = h.pool.Exec(ctx, `UPDATE video_practice_sets SET generation_status='failed' WHERE id=$1`, setID)
			_, _ = h.pool.Exec(ctx, `UPDATE video_practice_items SET status='omitted' WHERE set_id=$1 AND kind='comprehension'`, setID)
			ct, _ := h.pool.Exec(ctx, `UPDATE video_practice_sets SET status='completed',completed_at=now() WHERE id=$1 AND status='active' AND NOT EXISTS(SELECT 1 FROM video_practice_items WHERE set_id=$1 AND status IN ('ready','pending') AND completed_at IS NULL)`, setID)
			if ct.RowsAffected() > 0 {
				h.analytics.CaptureOnce(user.String(), "practice set completed", setID.String(), map[string]any{"language": language, "source": "youtube", "set_id": setID.String()})
			}
			h.analytics.CaptureOnce(user.String(), "practice question failed", setID.String(), map[string]any{"language": language, "stage": "enqueue"})
		}
	} else {
		_, _ = h.pool.Exec(ctx, `UPDATE video_practice_sets SET generation_status='failed' WHERE id=$1`, setID)
		_, _ = h.pool.Exec(ctx, `UPDATE video_practice_items SET status='omitted' WHERE set_id=$1 AND kind='comprehension'`, setID)
	}
	return connect.NewResponse(&practicev1.StartSetResponse{SetId: setID.String()}), nil
}
func nullableMS(ok bool, v int) any {
	if ok {
		return v
	}
	return nil
}
func (h *VideoPracticeHandler) GetSet(ctx context.Context, req *connect.Request[practicev1.GetSetRequest]) (*connect.Response[practicev1.GetSetResponse], error) {
	user, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	id, err := parsePracticeID(req.Msg.SetId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	out := &practicev1.GetSetResponse{Excerpt: &practicev1.Excerpt{}}
	var start, end pgtype.Int4
	err = h.pool.QueryRow(ctx, `SELECT s.id::text,s.text_id::text,s.language,s.status,s.token_start,s.token_end,s.start_millis,s.end_millis,s.excerpt,s.translation,s.generation_status,t.thread_id::text,s.adaptive,s.begun_at IS NOT NULL FROM video_practice_sets s JOIN texts t ON t.id=s.text_id WHERE s.id=$1 AND s.user_id=$2`, id, user).Scan(&out.SetId, &out.TextId, &out.Language, &out.Status, &out.Excerpt.TokenStart, &out.Excerpt.TokenEnd, &start, &end, &out.Excerpt.Text, &out.Translation, &out.GenerationStatus, &out.ThreadId, &out.Adaptive, &out.Begun)
	if err != nil {
		return nil, practiceErr(err)
	}
	if start.Valid && end.Valid {
		out.Excerpt.StartMillis = start.Int32
		out.Excerpt.EndMillis = end.Int32
		out.Excerpt.HasAudio = true
	}
	// A comprehension slot is due once every ready item before it is done
	// (for four-item sets, the opening activity). An unfinished model request
	// is omitted so it cannot hold the learner up.
	if out.Status == "active" {
		ct, e := h.pool.Exec(ctx, `UPDATE video_practice_items c SET status='omitted' WHERE c.set_id=$1 AND c.kind='comprehension' AND c.status='pending' AND EXISTS(SELECT 1 FROM video_practice_items e WHERE e.set_id=$1 AND e.position<c.position AND e.completed_at IS NOT NULL) AND NOT EXISTS(SELECT 1 FROM video_practice_items e WHERE e.set_id=$1 AND e.position<c.position AND e.status='ready' AND e.completed_at IS NULL)`, id)
		if e != nil {
			return nil, practiceErr(e)
		}
		if ct.RowsAffected() > 0 {
			_, _ = h.pool.Exec(ctx, `UPDATE video_practice_sets SET generation_status='failed' WHERE id=$1 AND generation_status='pending'`, id)
			h.analytics.CaptureOnce(user.String(), "practice question omitted", id.String(), map[string]any{"language": out.Language, "stage": "slot"})
			completed, _ := h.pool.Exec(ctx, `UPDATE video_practice_sets SET status='completed',completed_at=now() WHERE id=$1 AND status='active' AND NOT EXISTS(SELECT 1 FROM video_practice_items WHERE set_id=$1 AND status IN ('ready','pending') AND completed_at IS NULL)`, id)
			if completed.RowsAffected() > 0 {
				out.Status = "completed"
				h.analytics.CaptureOnce(user.String(), "practice set completed", id.String(), map[string]any{"language": out.Language, "source": "youtube", "set_id": id.String()})
			}
		}
	}
	rows, err := h.pool.Query(ctx, `SELECT i.id::text,i.position,i.kind,i.prompt::text,i.status,i.completed_at IS NOT NULL,COALESCE((SELECT json_build_object('status',a.status,'correct',a.correct,'feedback',a.feedback)::text FROM video_practice_attempts a WHERE a.item_id=i.id ORDER BY a.created_at DESC LIMIT 1),''),i.token_start,i.token_end,CASE WHEN i.completed_at IS NOT NULL OR $2 <> 'active' THEN i.answer::text ELSE '' END FROM video_practice_items i WHERE i.set_id=$1 ORDER BY i.position`, id, out.Status)
	if err != nil {
		return nil, practiceErr(err)
	}
	defer rows.Close()
	for rows.Next() {
		item := &practicev1.Item{}
		if err = rows.Scan(&item.Id, &item.Position, &item.Kind, &item.PromptJson, &item.Status, &item.Completed, &item.AttemptJson, &item.TokenStart, &item.TokenEnd, &item.AnswerJson); err != nil {
			return nil, practiceErr(err)
		}
		out.Items = append(out.Items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, practiceErr(err)
	}
	rows.Close()
	if out.Adaptive {
		if out.Roster, err = rosterProto(ctx, h.pool, id); err != nil {
			return nil, practiceErr(err)
		}
		if !out.Begun && out.Status == "active" {
			set, e := loadVideoSet(ctx, h.pool, user, id, false)
			if e == nil {
				out.ReviewCandidates, e = reviewCandidatesProto(ctx, h.pool, user, set)
			}
			if e != nil {
				return nil, practiceErr(e)
			}
		}
	}
	return connect.NewResponse(out), nil
}
func (h *VideoPracticeHandler) SubmitAnswer(ctx context.Context, req *connect.Request[practicev1.SubmitAnswerRequest]) (*connect.Response[practicev1.SubmitAnswerResponse], error) {
	user, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	setID, err := parsePracticeID(req.Msg.SetId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	itemID, err := parsePracticeID(req.Msg.ItemId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	submissionID, err := parsePracticeID(req.Msg.SubmissionId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return nil, practiceErr(err)
	}
	defer tx.Rollback(ctx)
	var kind, status, language, answerJSON, setStatus string
	var textID pgtype.UUID
	var tokenStart, tokenEnd int32
	var userWord pgtype.UUID
	var adaptive, again bool
	err = tx.QueryRow(ctx, `SELECT i.kind,i.status,i.answer::text,s.language,s.text_id,i.token_start,i.token_end,i.user_word_id,s.status,s.adaptive,COALESCE((i.prompt->>'again')::boolean,false) FROM video_practice_items i JOIN video_practice_sets s ON s.id=i.set_id WHERE i.id=$1 AND s.id=$2 AND s.user_id=$3 FOR UPDATE OF i`, itemID, setID, user).Scan(&kind, &status, &answerJSON, &language, &textID, &tokenStart, &tokenEnd, &userWord, &setStatus, &adaptive, &again)
	if err != nil {
		return nil, practiceErr(err)
	}
	var priorStatus string
	var priorCorrect pgtype.Bool
	var priorFeedback string
	if e := tx.QueryRow(ctx, `SELECT status,correct,feedback FROM video_practice_attempts WHERE item_id=$1 AND submission_id=$2`, itemID, submissionID).Scan(&priorStatus, &priorCorrect, &priorFeedback); e == nil {
		return connect.NewResponse(&practicev1.SubmitAnswerResponse{Status: priorStatus, Correct: priorCorrect.Bool, Feedback: priorFeedback}), nil
	}
	if setStatus != "active" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("set is closed"))
	}
	if status != "ready" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("item is unavailable"))
	}
	var already bool
	_ = tx.QueryRow(ctx, `SELECT completed_at IS NOT NULL FROM video_practice_items WHERE id=$1`, itemID).Scan(&already)
	if already {
		return nil, connect.NewError(connect.CodeAlreadyExists, errors.New("item already answered"))
	}
	correct := false
	accentSlip := false
	feedback := ""
	attemptStatus := "graded"
	var answer map[string]string
	_ = json.Unmarshal([]byte(answerJSON), &answer)
	switch kind {
	case "meaning":
		correct = review.MatchesGloss(req.Msg.Answer, answer["translation"])
		if !correct {
			for _, alt := range strings.Split(answer["alternatives"], "|") {
				if alt != "" && review.MatchesGloss(req.Msg.Answer, alt) {
					correct = true
					break
				}
			}
		}
	case "dictation":
		correct = review.LineAccepted(req.Msg.Answer, answer["text"])
	case "comprehension", "recognition":
		correct = req.Msg.Answer == answer["correct"]
	case "cloze":
		// Accent or one-character slips count, as in the review runner's
		// recall card; the client shows the exact spelling alongside.
		correct = review.Compare(req.Msg.Answer, answer["text"]) != review.Incorrect
		if correct && review.AccentSlip(req.Msg.Answer, answer["text"]) {
			accentSlip = true
			feedback = "Check the accent: " + answer["text"]
		}
	case "shadow":
		shadowID, e := parsePracticeID(req.Msg.ShadowAttemptId)
		if e != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("shadow attempt required"))
		}
		e = tx.QueryRow(ctx, `SELECT COALESCE(pron_score,0)>=90 FROM pronunciation_attempts WHERE id=$1 AND user_id=$2 AND text_id=$3 AND token_start=$4 AND token_end=$5`, shadowID, user, textID, tokenStart, tokenEnd).Scan(&correct)
		if e != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("shadow attempt does not match item"))
		}
	case "use":
		if !userWord.Valid {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("save the word or skip this activity"))
		}
		attemptStatus = "pending"
		feedback = "Feedback is being prepared"
	default:
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("unsupported item"))
	}
	var attemptID pgtype.UUID
	err = tx.QueryRow(ctx, `INSERT INTO video_practice_attempts(item_id,submission_id,response,correct,feedback,status) VALUES($1,$2,$3,$4,$5,$6) RETURNING id`, itemID, submissionID, jsonValue(map[string]any{"answer": req.Msg.Answer, "shadow_attempt_id": req.Msg.ShadowAttemptId}), nullableCorrect(attemptStatus, correct), feedback, attemptStatus).Scan(&attemptID)
	if err != nil {
		return nil, practiceErr(err)
	}
	if skill := videoEvidenceSkill(kind); skill != "" && userWord.Valid {
		if err = applyVideoEvidence(ctx, tx, user, userWord, attemptID, correct, skill, kind, evidenceWeight(again, accentSlip)); err != nil {
			return nil, practiceErr(err)
		}
	}
	_, err = tx.Exec(ctx, `UPDATE video_practice_items SET completed_at=now() WHERE id=$1`, itemID)
	if err != nil {
		return nil, practiceErr(err)
	}
	if adaptive {
		// A use item is graded later; writing it is what finishes the word.
		if videoWordKind(kind) && userWord.Valid {
			if err = recordRosterAnswer(ctx, tx, setID, userWord, correct || kind == "use"); err != nil {
				return nil, practiceErr(err)
			}
		}
		if err = h.queueNext(ctx, tx, user, setID); err != nil {
			return nil, practiceErr(err)
		}
	}
	var remaining int
	err = tx.QueryRow(ctx, `SELECT count(*) FROM video_practice_items WHERE set_id=$1 AND status IN ('ready','pending') AND completed_at IS NULL`, setID).Scan(&remaining)
	if err != nil {
		return nil, practiceErr(err)
	}
	completed := false
	if remaining == 0 {
		_, err = tx.Exec(ctx, `UPDATE video_practice_sets SET status='completed',completed_at=now() WHERE id=$1 AND status='active'`, setID)
		if err != nil {
			return nil, practiceErr(err)
		}
		completed = true
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, practiceErr(err)
	}
	h.analytics.CaptureOnce(user.String(), "practice item answered", attemptID.String(), map[string]any{"language": language, "kind": kind, "status": attemptStatus, "correct": correct, "set_id": setID.String()})
	if completed {
		h.analytics.CaptureOnce(user.String(), "practice set completed", setID.String(), map[string]any{"language": language, "source": "youtube", "set_id": setID.String()})
	}
	if kind == "use" && h.jobs != nil {
		if e := jobs.Enqueue(ctx, h.jobs, jobs.TypeGradeVideoUse, attemptID.String(), asynq.MaxRetry(2)); e != nil {
			_, _ = h.pool.Exec(ctx, `UPDATE video_practice_attempts SET status='failed',feedback='Feedback is unavailable' WHERE id=$1 AND status='pending'`, attemptID)
		}
	} else if kind == "use" {
		_, _ = h.pool.Exec(ctx, `UPDATE video_practice_attempts SET status='failed',feedback='Feedback is unavailable' WHERE id=$1 AND status='pending'`, attemptID)
	}
	return connect.NewResponse(&practicev1.SubmitAnswerResponse{Status: attemptStatus, Correct: correct, Feedback: feedback}), nil
}
func nullableCorrect(status string, correct bool) any {
	if status == "pending" {
		return nil
	}
	return correct
}
func (h *VideoPracticeHandler) AbandonSet(ctx context.Context, req *connect.Request[practicev1.AbandonSetRequest]) (*connect.Response[practicev1.AbandonSetResponse], error) {
	user, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	id, err := parsePracticeID(req.Msg.SetId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	_, err = h.pool.Exec(ctx, `UPDATE video_practice_sets SET status='abandoned',completed_at=now() WHERE id=$1 AND user_id=$2 AND status='active'`, id, user)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("abandon set: %w", err))
	}
	return connect.NewResponse(&practicev1.AbandonSetResponse{}), nil
}

func (h *VideoPracticeHandler) ChooseUseWord(ctx context.Context, req *connect.Request[practicev1.ChooseUseWordRequest]) (*connect.Response[practicev1.ChooseUseWordResponse], error) {
	user, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	setID, err := parsePracticeID(req.Msg.SetId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	itemID, err := parsePracticeID(req.Msg.ItemId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return nil, practiceErr(err)
	}
	defer tx.Rollback(ctx)
	var textID pgtype.UUID
	var target, language string
	var token int32
	var existing pgtype.UUID
	var itemStatus string
	var adaptive bool
	err = tx.QueryRow(ctx, `SELECT s.text_id,s.target_language,s.language,i.token_start,i.user_word_id,i.status,s.adaptive FROM video_practice_items i JOIN video_practice_sets s ON s.id=i.set_id WHERE i.id=$1 AND s.id=$2 AND s.user_id=$3 AND s.status='active' AND i.kind='use' FOR UPDATE OF i`, itemID, setID, user).Scan(&textID, &target, &language, &token, &existing, &itemStatus, &adaptive)
	if err != nil {
		return nil, practiceErr(err)
	}
	if itemStatus == "omitted" {
		return connect.NewResponse(&practicev1.ChooseUseWordResponse{}), nil
	}
	newSave := req.Msg.Save && !existing.Valid
	completed := false
	if req.Msg.Save {
		if !existing.Valid {
			var lexeme, sense pgtype.UUID
			var startOffset, endOffset int32
			var pos, translation, content string
			err = tx.QueryRow(ctx, `SELECT tt.lexeme_id,tt.lexeme_sense_id,tt.start_offset,tt.end_offset,tt.pos,tt.translation,t.content FROM text_tokens tt JOIN texts t ON t.id=tt.text_id WHERE tt.text_id=$1 AND tt.position=$2`, textID, token).Scan(&lexeme, &sense, &startOffset, &endOffset, &pos, &translation, &content)
			if err != nil || !lexeme.Valid {
				return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("word cannot be saved"))
			}
			word, e := vocab.EnsureSavedLexeme(ctx, db.New(tx), user, lexeme, sense, target)
			if e != nil {
				return nil, practiceErr(e)
			}
			existing = word.ID
			snippet, snippetStart, snippetEnd := vocab.ExtractSnippetWithOffsets(content, startOffset, endOffset)
			_, e = tx.Exec(ctx, `INSERT INTO word_contexts(user_id,lexeme_id,lexeme_sense_id,user_word_id,text_id,start_offset,end_offset,token_position,snippet,pos,translation) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) ON CONFLICT (user_word_id,text_id,token_position) DO NOTHING`, user, lexeme, sense, word.ID, textID, snippetStart, snippetEnd, token, snippet, pos, translation)
			if e != nil {
				return nil, practiceErr(e)
			}
		}
		_, err = tx.Exec(ctx, `UPDATE video_practice_items SET user_word_id=$2,prompt=jsonb_set(prompt,'{needs_save}','false'::jsonb) WHERE id=$1`, itemID, existing)
	} else {
		_, err = tx.Exec(ctx, `UPDATE video_practice_items SET status='omitted' WHERE id=$1`, itemID)
		if err == nil && adaptive {
			// The word cleared its ladder to earn the use item; skipping the
			// sentence still leaves it learned.
			if existing.Valid {
				err = recordRosterAnswer(ctx, tx, setID, existing, true)
			}
			if err == nil {
				err = h.queueNext(ctx, tx, user, setID)
			}
		}
		if err == nil {
			ct, e := tx.Exec(ctx, `UPDATE video_practice_sets SET status='completed',completed_at=now() WHERE id=$1 AND NOT EXISTS(SELECT 1 FROM video_practice_items WHERE set_id=$1 AND status IN ('ready','pending') AND completed_at IS NULL)`, setID)
			err = e
			completed = ct.RowsAffected() > 0
		}
	}
	if err != nil {
		return nil, practiceErr(err)
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, practiceErr(err)
	}
	if newSave {
		h.analytics.Capture(user.String(), "practice word saved", map[string]any{"language": language, "source": "video_practice", "set_id": setID.String()})
	}
	if completed {
		h.analytics.CaptureOnce(user.String(), "practice set completed", setID.String(), map[string]any{"language": language, "source": "youtube", "set_id": setID.String()})
	}
	return connect.NewResponse(&practicev1.ChooseUseWordResponse{Ready: req.Msg.Save}), nil
}

// SkipItem omits a shadow item: unlike a give-up it records no attempt, so a
// learner without a mic isn't scored as having missed the line.
func (h *VideoPracticeHandler) SkipItem(ctx context.Context, req *connect.Request[practicev1.SkipItemRequest]) (*connect.Response[practicev1.SkipItemResponse], error) {
	user, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	setID, err := parsePracticeID(req.Msg.SetId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	itemID, err := parsePracticeID(req.Msg.ItemId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return nil, practiceErr(err)
	}
	defer tx.Rollback(ctx)
	var itemStatus string
	var completedAt pgtype.Timestamptz
	var language string
	var adaptive bool
	err = tx.QueryRow(ctx, `SELECT i.status,i.completed_at,s.language,s.adaptive FROM video_practice_items i JOIN video_practice_sets s ON s.id=i.set_id WHERE i.id=$1 AND s.id=$2 AND s.user_id=$3 AND s.status='active' AND i.kind='shadow' FOR UPDATE OF i`, itemID, setID, user).Scan(&itemStatus, &completedAt, &language, &adaptive)
	if err != nil {
		return nil, practiceErr(err)
	}
	if itemStatus == "omitted" {
		return connect.NewResponse(&practicev1.SkipItemResponse{}), nil
	}
	if completedAt.Valid {
		return nil, connect.NewError(connect.CodeAlreadyExists, errors.New("item already answered"))
	}
	if _, err = tx.Exec(ctx, `UPDATE video_practice_items SET status='omitted' WHERE id=$1`, itemID); err != nil {
		return nil, practiceErr(err)
	}
	if adaptive {
		if err = h.queueNext(ctx, tx, user, setID); err != nil {
			return nil, practiceErr(err)
		}
	}
	ct, err := tx.Exec(ctx, `UPDATE video_practice_sets SET status='completed',completed_at=now() WHERE id=$1 AND status='active' AND NOT EXISTS(SELECT 1 FROM video_practice_items WHERE set_id=$1 AND status IN ('ready','pending') AND completed_at IS NULL)`, setID)
	if err != nil {
		return nil, practiceErr(err)
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, practiceErr(err)
	}
	if ct.RowsAffected() > 0 {
		h.analytics.CaptureOnce(user.String(), "practice set completed", setID.String(), map[string]any{"language": language, "source": "youtube", "set_id": setID.String()})
	}
	return connect.NewResponse(&practicev1.SkipItemResponse{}), nil
}

// LinkSavedWords attaches words the learner saved after the set was planned
// (the listen-first screen saves the excerpt's new words on Begin) to the
// set's unfinished word items, so they record evidence and a use item stops
// asking to save. Word items carry their word's token in token_start.
func (h *VideoPracticeHandler) LinkSavedWords(ctx context.Context, req *connect.Request[practicev1.LinkSavedWordsRequest]) (*connect.Response[practicev1.LinkSavedWordsResponse], error) {
	user, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	setID, err := parsePracticeID(req.Msg.SetId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	ct, err := h.pool.Exec(ctx, `UPDATE video_practice_items i SET user_word_id=uw.id,prompt=CASE WHEN i.kind='use' THEN jsonb_set(i.prompt,'{needs_save}','false'::jsonb) ELSE i.prompt END FROM video_practice_sets s JOIN text_tokens t ON t.text_id=s.text_id JOIN user_words uw ON uw.user_id=s.user_id AND uw.lexeme_id=t.lexeme_id WHERE i.set_id=s.id AND s.id=$1 AND s.user_id=$2 AND s.status='active' AND i.kind IN ('recognition','cloze','meaning','use') AND i.user_word_id IS NULL AND i.completed_at IS NULL AND t.position=i.token_start`, setID, user)
	if err != nil {
		return nil, practiceErr(err)
	}
	return connect.NewResponse(&practicev1.LinkSavedWordsResponse{Linked: int32(ct.RowsAffected())}), nil
}

// videoEvidenceSkill maps a video item kind to the mastery skill it
// exercises, or "" for kinds that record no word evidence.
func videoEvidenceSkill(kind string) string {
	switch kind {
	case "meaning", "recognition":
		return mastery.SkillMeaningRecognition
	case "cloze":
		return mastery.SkillCuedRecall
	}
	return ""
}

func applyVideoEvidence(ctx context.Context, tx pgx.Tx, user, word, attemptID pgtype.UUID, correct bool, skill, kind string, weight float64) error {
	q := db.New(tx)
	rows, err := q.GetWordMasteryForWord(ctx, word)
	if err != nil {
		return err
	}
	prior := mastery.Composite(toSkillStates(rows))
	row, err := q.GetWordMastery(ctx, db.GetWordMasteryParams{UserWordID: word, Skill: skill, TargetForm: ""})
	if errors.Is(err, pgx.ErrNoRows) {
		row, err = q.UpsertWordMasteryBase(ctx, db.UpsertWordMasteryBaseParams{UserWordID: word, Skill: skill, TargetForm: ""})
	}
	if err != nil {
		return err
	}
	if prior > 0 && row.ProvisionalStrength == 0 && row.VerifiedPositiveWeight == 0 && row.VerifiedNegativeWeight == 0 {
		if err = q.SeedSkillPriorFromComposite(ctx, db.SeedSkillPriorFromCompositeParams{UserWordID: word, Skill: skill, TargetForm: "", ProvisionalProbability: prior, ProvisionalStrength: mastery.NewSkillPriorStrength, ModelVersion: mastery.ModelVersion}); err != nil {
			return err
		}
		row.ProvisionalProbability = prior
		row.ProvisionalStrength = mastery.NewSkillPriorStrength
	}
	outcome := 0.0
	if correct {
		outcome = 1
	}
	state := mastery.ApplyEvidence(mastery.State{ProvisionalProbability: row.ProvisionalProbability, ProvisionalStrength: row.ProvisionalStrength, VerifiedPositive: row.VerifiedPositiveWeight, VerifiedNegative: row.VerifiedNegativeWeight}, outcome, weight)
	if _, err = q.UpdateWordMastery(ctx, db.UpdateWordMasteryParams{UserWordID: word, Skill: skill, TargetForm: "", VerifiedPositiveWeight: state.VerifiedPositive, VerifiedNegativeWeight: state.VerifiedNegative, MasteryProbability: mastery.SkillScore(state, prior), LastEvidenceAt: pgtype.Timestamptz{Time: time.Now(), Valid: true}, ModelVersion: mastery.ModelVersion}); err != nil {
		return err
	}
	rows, err = q.GetWordMasteryForWord(ctx, word)
	if err != nil {
		return err
	}
	score := mastery.Composite(toSkillStates(rows))
	if _, err = q.InsertEvidenceEvent(ctx, db.InsertEvidenceEventParams{UserWordID: word, Skill: skill, Source: "video_practice", TargetForm: "", Outcome: outcome, Weight: weight, SourceID: attemptID, Metadata: jsonValue(map[string]any{"kind": kind}), MasteryAfter: pgtype.Float8{Float64: score, Valid: true}}); err != nil {
		return err
	}
	_, err = q.UpdateUserWordMasteryCache(ctx, db.UpdateUserWordMasteryCacheParams{ID: word, UserID: user, MasteryScore: score, Status: review.StatusFor(score, false)})
	return err
}

// evidenceWeight is the weight of one answer: a retry counts less, and an
// accent slip earns review.AccentSlipWeight of full credit.
func evidenceWeight(again, accentSlip bool) float64 {
	w := videopractice.RetryWeight(again)
	if accentSlip {
		w *= review.AccentSlipWeight
	}
	return w
}
