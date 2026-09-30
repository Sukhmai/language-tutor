package practice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/videopractice"
)

// questionsForSet shares model-written questions across copies of one immutable
// welcome lesson. The session-level advisory lock covers the cache miss and
// model call, so simultaneous first learners cannot all generate the same pair.
func (h *Handlers) questionsForSet(ctx context.Context, lesson pgtype.UUID, start, end int32, excerpt, translation, language, target string, count int) ([]PracticeQuestion, string, error) {
	targetCount := count
	if lesson.Valid && targetCount < videopractice.ComprehensionSlots {
		// A learner may have moved past a pending slot before this job ran.
		// Still fill the complete shared pair for future learners.
		targetCount = videopractice.ComprehensionSlots
	}
	generate := func() ([]PracticeQuestion, error) {
		return generatePracticeQuestions(ctx, h.questionClient, h.questionModel, excerpt, translation, language, target, targetCount)
	}
	if !lesson.Valid {
		questions, err := generate()
		return questions, "generated", err
	}
	conn, err := h.pool.Acquire(ctx)
	if err != nil {
		return nil, "", err
	}
	defer conn.Release()
	key := welcomeQuestionLockKey(lesson.String(), start, end)
	if _, err = conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, key); err != nil {
		return nil, "", err
	}
	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, unlockErr := conn.Exec(unlockCtx, `SELECT pg_advisory_unlock($1)`, key); unlockErr != nil {
			// The lock belongs to this connection; discard it if release fails.
			conn.Conn().Close(context.Background())
		}
	}()
	var encoded []byte
	err = conn.QueryRow(ctx, `SELECT questions FROM welcome_practice_questions WHERE lesson_id=$1 AND token_start=$2 AND token_end=$3`, lesson, start, end).Scan(&encoded)
	if err == nil {
		var questions []PracticeQuestion
		if err = json.Unmarshal(encoded, &questions); err != nil {
			return nil, "", err
		}
		if len(questions) != videopractice.ComprehensionSlots {
			return nil, "", fmt.Errorf("welcome question bank has %d questions, expected %d", len(questions), videopractice.ComprehensionSlots)
		}
		for _, question := range questions {
			if err = validateQuestion(question, excerpt); err != nil {
				return nil, "", fmt.Errorf("invalid cached welcome question: %w", err)
			}
		}
		return questions[:count], "shared", nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, "", err
	}
	questions, err := generate()
	if err != nil {
		return nil, "", err
	}
	// A partial result still lets this learner continue, but it is not stored
	// as the shared pair. A later set can retry filling the bank.
	if len(questions) == targetCount {
		encoded, err = json.Marshal(questions)
		if err != nil {
			return nil, "", err
		}
		if _, err = conn.Exec(ctx, `INSERT INTO welcome_practice_questions (lesson_id,token_start,token_end,questions) VALUES ($1,$2,$3,$4)`, lesson, start, end, encoded); err != nil {
			return nil, "", err
		}
	}
	if len(questions) > count {
		questions = questions[:count]
	}
	return questions, "generated", nil
}

func welcomeQuestionLockKey(lesson string, start, end int32) int64 {
	h := fnv.New64a()
	fmt.Fprintf(h, "welcome-questions:%s:%d:%d:%d", lesson, start, end, videopractice.ComprehensionSlots)
	return int64(h.Sum64())
}
