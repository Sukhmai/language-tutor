package practice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/db"
	analyzerv1 "github.com/sukhmai/language-tutor/internal/gen/analyzer/v1"
	"github.com/sukhmai/language-tutor/internal/jobs"
	"github.com/sukhmai/language-tutor/internal/mastery"
	"github.com/sukhmai/language-tutor/internal/review"
)

func (h *Handlers) HandleGradeVideoUse(ctx context.Context, task *asynq.Task) error {
	var payload jobs.TextPayload
	if err := json.Unmarshal(task.Payload(), &payload); err != nil {
		return err
	}
	var id pgtype.UUID
	if err := id.Scan(payload.TextID); err != nil {
		return err
	}
	var user, word pgtype.UUID
	var language, targetLanguage, excerpt, lemma, translation, responseText string
	err := h.pool.QueryRow(ctx, `SELECT s.user_id,i.user_word_id,s.language,s.target_language,s.excerpt,i.answer->>'lemma',i.answer->>'translation',a.response->>'answer' FROM video_practice_attempts a JOIN video_practice_items i ON i.id=a.item_id JOIN video_practice_sets s ON s.id=i.set_id WHERE a.id=$1 AND a.status='pending' AND i.kind='use'`, id).Scan(&user, &word, &language, &targetLanguage, &excerpt, &lemma, &translation, &responseText)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	analysis, err := h.analyzer.Analyze(ctx, responseText, language)
	if err != nil {
		return h.videoUseRetryOrFail(ctx, id, user, language, err)
	}
	found := false
	lemmas := make([]string, 0, len(analysis.Tokens))
	for _, t := range analysis.Tokens {
		lemmas = append(lemmas, t.Lemma)
		if strings.EqualFold(t.Lemma, lemma) {
			found = true
		}
	}
	grade, err := h.grader.Grade(ctx, GradeInput{Language: language, FeedbackLanguage: targetLanguage, TargetLemma: lemma, TargetTranslation: translation, SourceSentence: excerpt, Answer: responseText, AnalyzerFoundLemma: found, AnalyzerLemmas: lemmas})
	if err != nil {
		return h.videoUseRetryOrFail(ctx, id, user, language, err)
	}
	outcome, points := productionScores(grade)
	// Best effort: the sentence is still graded without hover glosses.
	tokensJSON := h.learnerTokensJSON(ctx, language, targetLanguage, analysis.Tokens)
	tx, err := h.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var status string
	err = tx.QueryRow(ctx, `SELECT status FROM video_practice_attempts WHERE id=$1 FOR UPDATE`, id).Scan(&status)
	if err != nil {
		return err
	}
	if status != "pending" {
		return nil
	}
	q := h.queries.WithTx(tx)
	priorRows, err := q.GetWordMasteryForWord(ctx, word)
	if err != nil {
		return err
	}
	prior := mastery.Composite(toSkillStates(priorRows))
	row, err := q.GetWordMastery(ctx, db.GetWordMasteryParams{UserWordID: word, Skill: mastery.SkillProduction, TargetForm: ""})
	if errors.Is(err, pgx.ErrNoRows) {
		row, err = q.UpsertWordMasteryBase(ctx, db.UpsertWordMasteryBaseParams{UserWordID: word, Skill: mastery.SkillProduction, TargetForm: ""})
	}
	if err != nil {
		return err
	}
	if prior > 0 && row.ProvisionalStrength == 0 && row.VerifiedPositiveWeight == 0 && row.VerifiedNegativeWeight == 0 {
		if err = q.SeedSkillPriorFromComposite(ctx, db.SeedSkillPriorFromCompositeParams{UserWordID: word, Skill: mastery.SkillProduction, TargetForm: "", ProvisionalProbability: prior, ProvisionalStrength: mastery.NewSkillPriorStrength, ModelVersion: mastery.ModelVersion}); err != nil {
			return err
		}
		row.ProvisionalProbability = prior
		row.ProvisionalStrength = mastery.NewSkillPriorStrength
	}
	state := mastery.ApplyEvidence(mastery.State{ProvisionalProbability: row.ProvisionalProbability, ProvisionalStrength: row.ProvisionalStrength, VerifiedPositive: row.VerifiedPositiveWeight, VerifiedNegative: row.VerifiedNegativeWeight}, outcome, 1)
	if _, err = q.UpdateWordMastery(ctx, db.UpdateWordMasteryParams{UserWordID: word, Skill: mastery.SkillProduction, TargetForm: "", VerifiedPositiveWeight: state.VerifiedPositive, VerifiedNegativeWeight: state.VerifiedNegative, MasteryProbability: mastery.SkillScore(state, prior), LastEvidenceAt: pgtype.Timestamptz{Valid: true, Time: time.Now()}, ModelVersion: mastery.ModelVersion}); err != nil {
		return err
	}
	rows, err := q.GetWordMasteryForWord(ctx, word)
	if err != nil {
		return err
	}
	score := mastery.Composite(toSkillStates(rows))
	evidence, _ := json.Marshal(map[string]any{"points": points, "target_use": grade.TargetUse})
	if _, err = q.InsertEvidenceEvent(ctx, db.InsertEvidenceEventParams{UserWordID: word, Skill: mastery.SkillProduction, Source: "video_practice", TargetForm: "", Outcome: outcome, Weight: 1, SourceID: id, Metadata: evidence, MasteryAfter: pgtype.Float8{Float64: score, Valid: true}}); err != nil {
		return err
	}
	if _, err = q.UpdateUserWordMasteryCache(ctx, db.UpdateUserWordMasteryCacheParams{ID: word, UserID: user, MasteryScore: score, Status: review.StatusFor(score, false)}); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE video_practice_attempts SET status='graded',correct=$2,feedback=$3,response=response || jsonb_build_object('correction',$4::text,'tokens',$5::jsonb) WHERE id=$1`, id, outcome >= 0.5, grade.Feedback, grade.Correction, tokensJSON)
	if err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	h.analytics.CaptureOnce(user.String(), "practice use graded", id.String(), map[string]any{"language": language, "status": "graded", "points": points})
	return nil
}
func (h *Handlers) videoUseRetryOrFail(ctx context.Context, id, user pgtype.UUID, language string, cause error) error {
	retry, _ := asynq.GetRetryCount(ctx)
	max, _ := asynq.GetMaxRetry(ctx)
	if retry < max {
		return fmt.Errorf("video use: %w", cause)
	}
	_, _ = h.pool.Exec(ctx, `UPDATE video_practice_attempts SET status='failed',feedback='Feedback is unavailable' WHERE id=$1 AND status='pending'`, id)
	h.analytics.CaptureOnce(user.String(), "practice use failed", id.String(), map[string]any{"language": language, "stage": "grading"})
	return nil
}

// learnerToken is one analyzed word of a learner-written sentence, shaped like
// the frontend's Token so it renders through the same hover card. The sentence
// is not a stored text, so there is no position or lexeme: the card is
// read-only (gloss and morphology, no save).
type learnerToken struct {
	Surface     string `json:"surface"`
	Lemma       string `json:"lemma"`
	Pos         string `json:"pos"`
	Tense       string `json:"tense"`
	Mood        string `json:"mood"`
	Person      string `json:"person"`
	Number      string `json:"number"`
	Start       int32  `json:"start"`
	End         int32  `json:"end"`
	Translation string `json:"translation"`
}

// learnerTokensJSON is the analyzer's tokens for a written sentence plus each
// lemma's first dictionary gloss, as JSON for the attempt's response. Never
// nil: a failed gloss lookup just leaves the translations blank.
func (h *Handlers) learnerTokensJSON(ctx context.Context, language, targetLanguage string, tokens []*analyzerv1.AnalyzerToken) []byte {
	lemmaSet := make(map[string]struct{}, len(tokens))
	for _, t := range tokens {
		if t.Lemma != "" {
			lemmaSet[strings.ToLower(t.Lemma)] = struct{}{}
		}
	}
	lemmas := make([]string, 0, len(lemmaSet))
	for lemma := range lemmaSet {
		lemmas = append(lemmas, lemma)
	}
	type key struct{ lemma, pos string }
	gloss := map[key]string{}
	if len(lemmas) > 0 {
		// Rows arrive ordered dictionary-first, then by sense rank, so the first
		// row per (lemma, pos) is the default gloss.
		if rows, err := h.queries.GetLemmaSenses(ctx, db.GetLemmaSensesParams{Language: language, TargetLanguage: targetLanguage, Lemmas: lemmas}); err == nil {
			for _, r := range rows {
				if _, seen := gloss[key{r.Lemma, r.Pos}]; !seen {
					gloss[key{r.Lemma, r.Pos}] = r.Translation
				}
			}
		}
	}
	out := make([]learnerToken, 0, len(tokens))
	for _, t := range tokens {
		out = append(out, learnerToken{
			Surface: t.Surface, Lemma: t.Lemma, Pos: t.Pos, Tense: t.Tense, Mood: t.Mood, Person: t.Person, Number: t.Number,
			Start: t.Start, End: t.End, Translation: gloss[key{strings.ToLower(t.Lemma), t.Pos}],
		})
	}
	encoded, err := json.Marshal(out)
	if err != nil {
		return []byte("[]")
	}
	return encoded
}
