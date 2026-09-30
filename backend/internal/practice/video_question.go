package practice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/jobs"
)

type PracticeQuestion struct {
	Question string   `json:"question"`
	Options  []string `json:"options"`
	Correct  int      `json:"correct"`
	Evidence string   `json:"evidence"`
}

func validateQuestion(q PracticeQuestion, excerpt string) error {
	if strings.TrimSpace(q.Question) == "" || len(q.Options) != 4 || q.Correct < 0 || q.Correct >= 4 {
		return errors.New("invalid question shape")
	}
	seen := map[string]bool{}
	for _, o := range q.Options {
		key := strings.ToLower(strings.TrimSpace(o))
		if key == "" || seen[key] {
			return errors.New("invalid options")
		}
		seen[key] = true
	}
	if !strings.Contains(strings.ToLower(excerpt), strings.ToLower(strings.TrimSpace(q.Evidence))) || strings.TrimSpace(q.Evidence) == "" {
		return errors.New("evidence absent from excerpt")
	}
	return nil
}
func (h *Handlers) HandleGeneratePracticeQuestion(ctx context.Context, task *asynq.Task) error {
	var payload jobs.TextPayload
	if err := json.Unmarshal(task.Payload(), &payload); err != nil {
		return err
	}
	var id pgtype.UUID
	if err := id.Scan(payload.TextID); err != nil {
		return err
	}
	var excerpt, translation, language, target string
	var user, lesson pgtype.UUID
	var tokenStart, tokenEnd int32
	err := h.pool.QueryRow(ctx, `SELECT s.excerpt,s.translation,s.language,s.target_language,s.user_id,s.token_start,s.token_end,p.lesson_id
FROM video_practice_sets s LEFT JOIN welcome_provisions p ON p.text_id=s.text_id AND p.user_id=s.user_id
WHERE s.id=$1 AND s.generation_status='pending'`, id).Scan(&excerpt, &translation, &language, &target, &user, &tokenStart, &tokenEnd, &lesson)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var slots []pgtype.UUID
	rows, err := h.pool.Query(ctx, `SELECT id FROM video_practice_items WHERE set_id=$1 AND kind='comprehension' AND status='pending' ORDER BY position`, id)
	if err != nil {
		return err
	}
	for rows.Next() {
		var slot pgtype.UUID
		if err = rows.Scan(&slot); err != nil {
			rows.Close()
			return err
		}
		slots = append(slots, slot)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	if len(slots) == 0 {
		_, err = h.pool.Exec(ctx, `UPDATE video_practice_sets SET generation_status='failed' WHERE id=$1 AND generation_status='pending'`, id)
		return err
	}
	questions, questionSource, err := h.questionsForSet(ctx, lesson, tokenStart, tokenEnd, excerpt, translation, language, target, len(slots))
	if err != nil {
		retry, _ := asynq.GetRetryCount(ctx)
		max, _ := asynq.GetMaxRetry(ctx)
		if retry < max {
			return err
		}
		_, _ = h.pool.Exec(ctx, `UPDATE video_practice_items SET status='omitted' WHERE set_id=$1 AND kind='comprehension' AND status='pending'`, id)
		_, _ = h.pool.Exec(ctx, `UPDATE video_practice_sets SET generation_status='failed' WHERE id=$1`, id)
		h.completeIfDone(ctx, id, user, language)
		h.analytics.CaptureOnce(user.String(), "practice question failed", id.String(), map[string]any{"language": language, "stage": "generation"})
		return nil
	}
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	// Slots beyond the valid questions are omitted rather than left pending.
	for i, slot := range slots {
		if i >= len(questions) {
			if _, err = tx.Exec(ctx, `UPDATE video_practice_items SET status='omitted' WHERE id=$1 AND status='pending'`, slot); err != nil {
				return err
			}
			continue
		}
		prompt, _ := json.Marshal(map[string]any{"instruction": questions[i].Question, "options": questions[i].Options, "section": "focus"})
		answer, _ := json.Marshal(map[string]any{"correct": fmt.Sprint(questions[i].Correct), "evidence": questions[i].Evidence})
		if _, err = tx.Exec(ctx, `UPDATE video_practice_items SET prompt=$2,answer=$3,status='ready' WHERE id=$1 AND status='pending'`, slot, prompt, answer); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE video_practice_sets SET generation_status='ready' WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	h.analytics.CaptureOnce(user.String(), "practice question prepared", id.String(), map[string]any{
		"language": language, "source": "youtube", "question_source": questionSource,
		"question_count": len(questions), "set_id": id.String(),
	})
	if len(questions) < len(slots) {
		h.completeIfDone(ctx, id, user, language)
	}
	return nil
}

// completeIfDone closes a set whose only unfinished items were just omitted.
func (h *Handlers) completeIfDone(ctx context.Context, id, user pgtype.UUID, language string) {
	ct, _ := h.pool.Exec(ctx, `UPDATE video_practice_sets SET status='completed',completed_at=now() WHERE id=$1 AND status='active' AND NOT EXISTS(SELECT 1 FROM video_practice_items WHERE set_id=$1 AND status IN ('ready','pending') AND completed_at IS NULL)`, id)
	if ct.RowsAffected() > 0 {
		h.analytics.CaptureOnce(user.String(), "practice set completed", id.String(), map[string]any{"language": language, "source": "youtube", "set_id": id.String()})
	}
}

// generatePracticeQuestions asks for n questions on different details and
// returns the valid, distinct ones (at least one, or an error to retry).
func generatePracticeQuestions(ctx context.Context, client anthropic.Client, model anthropic.Model, excerpt, translation, language, target string, n int) ([]PracticeQuestion, error) {
	input, _ := json.Marshal(map[string]string{"excerpt": excerpt, "translation": translation, "language": language, "target_language": target})
	system := fmt.Sprintf(`Make %d multiple choice comprehension questions about the excerpt, each about a different detail. Use the target language for the questions and choices. Return only JSON: {"questions":[{"question":"...","options":["...","...","...","..."],"correct":0,"evidence":"exact short substring from excerpt that proves the answer"}]}. Exactly four distinct options per question. Each question must be answerable from the excerpt alone.`, n)
	response, err := client.Messages.New(ctx, anthropic.MessageNewParams{Model: model, MaxTokens: int64(450 * n), Temperature: anthropic.Float(0), System: []anthropic.TextBlockParam{{Text: system}}, Messages: []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(string(input)))}})
	if err != nil {
		return nil, err
	}
	var output strings.Builder
	for _, b := range response.Content {
		output.WriteString(b.AsText().Text)
	}
	return parseQuestions(output.String(), excerpt, n)
}

func parseQuestions(output, excerpt string, n int) ([]PracticeQuestion, error) {
	var parsed struct {
		Questions []PracticeQuestion `json:"questions"`
	}
	if err := json.Unmarshal([]byte(stripJSONFence(output)), &parsed); err != nil {
		return nil, err
	}
	var valid []PracticeQuestion
	seen := map[string]bool{}
	var lastErr error = errors.New("no questions returned")
	for _, q := range parsed.Questions {
		if err := validateQuestion(q, excerpt); err != nil {
			lastErr = err
			continue
		}
		key := strings.ToLower(strings.TrimSpace(q.Question))
		if seen[key] {
			continue
		}
		seen[key] = true
		valid = append(valid, q)
		if len(valid) == n {
			break
		}
	}
	if len(valid) == 0 {
		return nil, lastErr
	}
	return valid, nil
}
