// recompute_mastery replays the append-only evidence_events log through the
// current mastery model (internal/mastery) and rewrites the derived caches:
// word_mastery verified weights + mastery_probability, evidence_events
// mastery_after, and user_words.mastery_score/status.
//
// It is idempotent and safe to re-run. Run manually after changing the
// mastery model:
//
//	DATABASE_URL=... go run ./db/seed/recompute_mastery
//
// Probe priors (word_mastery rows with provisional_strength > 0) are kept as
// the prior; verified evidence is rebuilt from scratch from the event log.
package main

import (
	"context"
	"log"
	"os"
	"sort"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sukhmai/language-tutor/internal/mastery"
	"github.com/sukhmai/language-tutor/internal/postgres"
	"github.com/sukhmai/language-tutor/internal/review"
)

type skillKey struct {
	skill      string
	targetForm string
}

type acc struct {
	st       mastery.State
	hadPrior bool // real probe prior -> keep provisional_*
	seeded   bool // prior inherited from the composite at first evidence
}

type skillMap map[skillKey]*acc

func (m skillMap) states() []mastery.SkillState {
	out := make([]mastery.SkillState, 0, len(m))
	for k, a := range m {
		out = append(out, mastery.SkillState{Skill: k.skill, State: a.st})
	}
	return out
}

func main() {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("DATABASE_URL is not set")
	}

	ctx := context.Background()
	pool, err := postgres.New(ctx, dsn)
	if err != nil {
		log.Fatalf("postgres: %v", err)
	}
	defer pool.Close()

	wordIDs, err := collectWordIDs(ctx, pool)
	if err != nil {
		log.Fatalf("collect word ids: %v", err)
	}
	log.Printf("recomputing mastery for %d words", len(wordIDs))

	tx, err := pool.Begin(ctx)
	if err != nil {
		log.Fatalf("begin: %v", err)
	}
	defer tx.Rollback(ctx)

	var wordsChanged, rowsChanged, eventsChanged int
	for _, wid := range wordIDs {
		w, e, ev, err := recomputeWord(ctx, tx, wid)
		if err != nil {
			log.Fatalf("word %s: %v", wid, err)
		}
		wordsChanged += w
		rowsChanged += e
		eventsChanged += ev
	}

	if err := tx.Commit(ctx); err != nil {
		log.Fatalf("commit: %v", err)
	}
	log.Printf("done: %d user_words, %d word_mastery rows, %d evidence_events updated",
		wordsChanged, rowsChanged, eventsChanged)
}

func collectWordIDs(ctx context.Context, pool *pgxpool.Pool) ([]string, error) {
	rows, err := pool.Query(ctx, `
		SELECT user_word_id FROM word_mastery
		UNION
		SELECT user_word_id FROM evidence_events`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func recomputeWord(ctx context.Context, tx pgx.Tx, wordID string) (wordsChanged, rowsChanged, eventsChanged int, err error) {
	skills := skillMap{}

	// Seed from existing rows: keep real priors, discard verified weights.
	mrows, err := tx.Query(ctx, `
		SELECT skill, target_form, provisional_probability, provisional_strength
		FROM word_mastery WHERE user_word_id = $1`, wordID)
	if err != nil {
		return 0, 0, 0, err
	}
	for mrows.Next() {
		var k skillKey
		var prob, strength float64
		if err := mrows.Scan(&k.skill, &k.targetForm, &prob, &strength); err != nil {
			mrows.Close()
			return 0, 0, 0, err
		}
		a := &acc{}
		if strength > 0 {
			a.st.ProvisionalProbability = prob
			a.st.ProvisionalStrength = strength
			a.hadPrior = true
		}
		skills[k] = a
	}
	mrows.Close()
	if err := mrows.Err(); err != nil {
		return 0, 0, 0, err
	}

	// Replay the event log in order.
	type event struct {
		id      string
		key     skillKey
		outcome float64
		// weight is replayed as stored: products set it (retry, accent
		// slip, source quality) at write time via learner.Record.
		weight float64
	}
	erows, err := tx.Query(ctx, `
		SELECT id, skill, target_form, outcome, weight
		FROM evidence_events WHERE user_word_id = $1
		ORDER BY created_at, id`, wordID)
	if err != nil {
		return 0, 0, 0, err
	}
	var events []event
	for erows.Next() {
		var e event
		if err := erows.Scan(&e.id, &e.key.skill, &e.key.targetForm, &e.outcome, &e.weight); err != nil {
			erows.Close()
			return 0, 0, 0, err
		}
		events = append(events, e)
	}
	erows.Close()
	if err := erows.Err(); err != nil {
		return 0, 0, 0, err
	}

	masteryAfter := make(map[string]float64, len(events))
	for _, e := range events {
		a := skills[e.key]
		if a == nil {
			a = &acc{}
			skills[e.key] = a
		}
		// First direct evidence for a skill that has no probe prior of its
		// own: seed the prior from the word's current composite, so the
		// skill's introduction does not move the number (mirrors
		// SubmitAnswer's SeedSkillPriorFromComposite).
		if !a.hadPrior && !a.seeded && a.st.VerifiedPositive+a.st.VerifiedNegative == 0 {
			if c := mastery.Composite(skills.states()); c > 0 {
				a.st.ProvisionalProbability = c
				a.st.ProvisionalStrength = mastery.NewSkillPriorStrength
				a.seeded = true
			}
		}
		a.st = mastery.ApplyEvidence(a.st, e.outcome, e.weight)
		masteryAfter[e.id] = mastery.Composite(skills.states())
	}

	composite := mastery.Composite(skills.states())

	// Persist per-skill rows (stable order for deterministic logs).
	keys := make([]skillKey, 0, len(skills))
	for k := range skills {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].skill != keys[j].skill {
			return keys[i].skill < keys[j].skill
		}
		return keys[i].targetForm < keys[j].targetForm
	})
	for _, k := range keys {
		a := skills[k]
		var provProb, provStrength float64
		if a.hadPrior || a.seeded {
			provProb = a.st.ProvisionalProbability
			provStrength = a.st.ProvisionalStrength
		}
		score := 0.0
		if a.st.ProvisionalStrength > 0 || a.st.VerifiedPositive+a.st.VerifiedNegative > 0 {
			score = mastery.SkillScore(a.st, composite)
		}
		ct, err := tx.Exec(ctx, `
			INSERT INTO word_mastery (
				user_word_id, skill, target_form,
				provisional_probability, provisional_strength,
				verified_positive_weight, verified_negative_weight,
				mastery_probability, model_version, updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,NOW())
			ON CONFLICT (user_word_id, skill, target_form) DO UPDATE SET
				provisional_probability  = EXCLUDED.provisional_probability,
				provisional_strength     = EXCLUDED.provisional_strength,
				verified_positive_weight = EXCLUDED.verified_positive_weight,
				verified_negative_weight = EXCLUDED.verified_negative_weight,
				mastery_probability      = EXCLUDED.mastery_probability,
				model_version            = EXCLUDED.model_version,
				updated_at               = NOW()`,
			wordID, k.skill, k.targetForm,
			provProb, provStrength,
			a.st.VerifiedPositive, a.st.VerifiedNegative,
			score, mastery.ModelVersion)
		if err != nil {
			return 0, 0, 0, err
		}
		rowsChanged += int(ct.RowsAffected())
	}

	// Snapshot mastery_after back onto each event.
	for _, e := range events {
		ct, err := tx.Exec(ctx,
			`UPDATE evidence_events SET mastery_after = $2 WHERE id = $1`,
			e.id, masteryAfter[e.id])
		if err != nil {
			return 0, 0, 0, err
		}
		eventsChanged += int(ct.RowsAffected())
	}

	// Refresh the word cache. Leave never-reviewed words in 'new'.
	status := review.StatusFor(composite, false)
	ct, err := tx.Exec(ctx, `
		UPDATE user_words
		SET mastery_score = $2,
		    status = CASE WHEN status = 'new' THEN status ELSE $3 END
		WHERE id = $1`, wordID, composite, status)
	if err != nil {
		return 0, 0, 0, err
	}
	wordsChanged += int(ct.RowsAffected())

	return wordsChanged, rowsChanged, eventsChanged, nil
}
