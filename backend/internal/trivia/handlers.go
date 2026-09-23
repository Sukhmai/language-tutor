package trivia

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sukhmai/language-tutor/internal/analytics"
	"github.com/sukhmai/language-tutor/internal/jobs"
	"github.com/sukhmai/language-tutor/internal/text"
	"github.com/sukhmai/language-tutor/internal/vocab/irt"
)

type GenerationHandlers struct {
	pool      *pgxpool.Pool
	model     GenerationModel
	validator Validator
	analytics *analytics.Client
}

func NewGenerationHandlers(pool *pgxpool.Pool, model GenerationModel, analyzer text.AnalyzerClient, a *analytics.Client) *GenerationHandlers {
	return &GenerationHandlers{pool: pool, model: model, validator: Validator{Analyzer: analyzer}, analytics: a}
}

func (h *GenerationHandlers) HandleGenerate(ctx context.Context, task *asynq.Task) error {
	var payload jobs.TriviaGenerationPayload
	if err := json.Unmarshal(task.Payload(), &payload); err != nil {
		return fmt.Errorf("decode payload: %w", err)
	}
	id, err := uuid.Parse(payload.BatchID)
	if err != nil {
		return fmt.Errorf("batch id: %w", err)
	}
	var userID pgtype.UUID
	var language, status string
	var requested, acceptedTotal, rejectedTotal int32
	err = h.pool.QueryRow(ctx, `UPDATE trivia_generation_batches SET status='running',started_at=COALESCE(started_at,NOW()) WHERE id=$1 AND status IN ('pending','running') RETURNING user_id,language,status,requested_count`, id).Scan(&userID, &language, &status, &requested)
	if err == nil {
		err = h.pool.QueryRow(ctx, `SELECT accepted_count,rejected_count FROM trivia_generation_batches WHERE id=$1`, id).Scan(&acceptedTotal, &rejectedTotal)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	remaining := requested - acceptedTotal
	if remaining < 0 {
		remaining = 0
	}
	targets, err := h.targets(ctx, userID, language, int(remaining))
	if err != nil {
		return h.failIfTerminal(ctx, id, userID, language, "target_query", err)
	}
	for start := 0; start < len(targets); start += 5 {
		end := min(start+5, len(targets))
		questions, e := h.model.Generate(ctx, targets[start:end])
		if e != nil {
			return h.failIfTerminal(ctx, id, userID, language, "model_generate", e)
		}
		if len(questions) != end-start {
			return h.failIfTerminal(ctx, id, userID, language, "malformed_output", errors.New("wrong generated count"))
		}
		items := make([]Generated, len(questions))
		valid := make([]bool, len(questions))
		chunkAccepted, chunkRejected := 0, 0
		for i, q := range questions {
			items[i] = Generated{Target: targets[start+i], Question: q}
			ApplyGeneratedMetadata(&items[i], start+i)
			if h.validator.Validate(ctx, items[i]) == nil {
				valid[i] = true
			} else {
				chunkRejected++
			}
		}
		crit, e := h.model.Critique(ctx, items)
		if e != nil {
			return h.failIfTerminal(ctx, id, userID, language, "critic_call", e)
		}
		criticOK := map[int]bool{}
		for _, c := range crit {
			criticOK[c.Index] = c.Accepted
		}
		tx, e := h.pool.Begin(ctx)
		if e != nil {
			return e
		}
		for i, g := range items {
			if !valid[i] || !criticOK[i] {
				if valid[i] {
					chunkRejected++
				}
				continue
			}
			body, _ := json.Marshal(g.Question)
			tag, e := tx.Exec(ctx, `INSERT INTO trivia_question_inventory(user_id,language,target_lexeme_id,target_band,frequency_rank,payload,model_version,prompt_version,critic_version,content_hash) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) ON CONFLICT(user_id,language,content_hash) DO NOTHING`, userID, language, g.Target.LexemeID, g.Target.Band, g.Target.FrequencyRank, body, h.model.Version(), PromptVersion, CriticVersion, ContentHash(g.Question))
			if e != nil {
				tx.Rollback(ctx)
				return h.failIfTerminal(ctx, id, userID, language, "persistence", e)
			}
			chunkAccepted += int(tag.RowsAffected())
		}
		if _, e = tx.Exec(ctx, `UPDATE trivia_generation_batches SET accepted_count=accepted_count+$2,rejected_count=rejected_count+$3 WHERE id=$1`, id, chunkAccepted, chunkRejected); e != nil {
			tx.Rollback(ctx)
			return h.failIfTerminal(ctx, id, userID, language, "persistence", e)
		}
		if e = tx.Commit(ctx); e != nil {
			return h.failIfTerminal(ctx, id, userID, language, "persistence", e)
		}
	}
	err = h.pool.QueryRow(ctx, `UPDATE trivia_generation_batches SET status='completed',completed_at=NOW() WHERE id=$1 RETURNING accepted_count,rejected_count`, id).Scan(&acceptedTotal, &rejectedTotal)
	if err != nil {
		return err
	}
	h.analytics.CaptureOnce(userID.String(), "trivia inventory generated", id.String(), map[string]any{"batch_id": id.String(), "language": language, "accepted_count": acceptedTotal, "rejected_count": rejectedTotal, "model_version": h.model.Version(), "prompt_version": PromptVersion, "critic_version": CriticVersion})
	return nil
}

func (h *GenerationHandlers) targets(ctx context.Context, userID pgtype.UUID, language string, limit int) ([]Target, error) {
	rows, err := h.pool.Query(ctx, `SELECT l.id,l.lemma,l.pos,COALESCE(lf.rank,50000),s.translation,uw.id IS NOT NULL,EXISTS(SELECT 1 FROM text_tokens tt JOIN texts t ON t.id=tt.text_id WHERE t.user_id=$1 AND tt.lexeme_id=l.id),COALESCE(wm.mastery_probability,0),a.theta FROM lexemes l JOIN lexeme_senses s ON s.lexeme_id=l.id AND s.sense_rank=1 AND s.status='canonical' LEFT JOIN lexeme_frequencies lf ON lf.language=l.language AND lf.lemma=l.lemma AND lf.pos=l.pos LEFT JOIN user_words uw ON uw.user_id=$1 AND uw.lexeme_id=l.id LEFT JOIN word_mastery wm ON wm.user_word_id=uw.id AND wm.skill='meaning_recognition' AND wm.target_form='' LEFT JOIN user_vocab_ability a ON a.user_id=$1 AND a.language=$2 WHERE l.language=$2 AND l.pos IN ('NOUN','VERB','ADJ','ADV') AND NOT EXISTS(SELECT 1 FROM trivia_question_inventory i WHERE i.user_id=$1 AND i.language=$2 AND i.target_lexeme_id=l.id AND i.status='ready') AND NOT EXISTS(SELECT 1 FROM trivia_run_items ri JOIN trivia_runs r ON r.id=ri.run_id WHERE r.user_id=$1 AND r.language=$2 AND ri.target_lexeme_id=l.id AND ri.presented_at>NOW()-CASE WHEN ri.result='correct' THEN INTERVAL '30 days' ELSE INTERVAL '7 days' END) ORDER BY lf.rank NULLS LAST LIMIT $3`, userID, language, limit*20)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var byBand = map[string][]Target{"warmup": {}, "frontier": {}, "stretch": {}}
	for rows.Next() {
		var id pgtype.UUID
		var lemma, pos, gloss string
		var rank int32
		var saved, encountered bool
		var mastery float64
		var theta pgtype.Float8
		if err = rows.Scan(&id, &lemma, &pos, &rank, &gloss, &saved, &encountered, &mastery, &theta); err != nil {
			return nil, err
		}
		prob := -1.0
		if theta.Valid && rank > 0 {
			prob = irt.ProbKnow(theta.Float64, math.Log(float64(rank)))
		}
		band := ""
		if saved && (mastery >= .75 || prob >= .80) {
			band = "warmup"
		} else if (saved || encountered) && (mastery >= .30 || prob >= .45) {
			band = "frontier"
		} else if !saved && prob >= .20 && prob < .45 {
			band = "stretch"
		} else if !theta.Valid && (saved || encountered) {
			band = "frontier"
		}
		if band != "" {
			byBand[band] = append(byBand[band], Target{LexemeID: id.String(), Lemma: lemma, POS: pos, Gloss: gloss, Band: band, FrequencyRank: rank})
		}
	}
	out := make([]Target, 0, limit)
	for len(out) < limit {
		progress := false
		for _, band := range []string{"warmup", "frontier", "stretch"} {
			if len(byBand[band]) > 0 {
				out = append(out, byBand[band][0])
				byBand[band] = byBand[band][1:]
				progress = true
				if len(out) == limit {
					break
				}
			}
		}
		if !progress {
			break
		}
	}
	return out, rows.Err()
}

func (h *GenerationHandlers) failIfTerminal(ctx context.Context, id uuid.UUID, userID pgtype.UUID, language, code string, cause error) error {
	retry, _ := asynq.GetRetryCount(ctx)
	maxRetry, _ := asynq.GetMaxRetry(ctx)
	if retry >= maxRetry {
		_, _ = h.pool.Exec(ctx, `UPDATE trivia_generation_batches SET status='failed',failure_code=$2,completed_at=NOW() WHERE id=$1`, id, code)
		h.analytics.CaptureOnce(userID.String(), "trivia inventory generation failed", id.String(), map[string]any{"batch_id": id.String(), "language": language, "failure_code": code})
		return fmt.Errorf("terminal %s: %w", code, cause)
	}
	return cause
}
