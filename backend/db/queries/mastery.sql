-- Mastery is an evidence-derived estimate, independent of FSRS scheduling.

-- name: UpsertWordMasteryBase :one
INSERT INTO word_mastery (user_word_id, skill, target_form)
VALUES ($1, $2, $3)
ON CONFLICT (user_word_id, skill, target_form) DO UPDATE
SET updated_at = word_mastery.updated_at
RETURNING *;

-- name: SeedSkillPriorFromComposite :exec
-- Seed a skill's prior from the word's current composite the first time it is
-- exercised, so introducing the skill does not move the composite (only the
-- answer that follows does). The guard makes this a no-op if the row already
-- carries a probe prior or any evidence.
UPDATE word_mastery
SET provisional_probability = $4,
    provisional_strength    = $5,
    model_version           = $6,
    updated_at              = NOW()
WHERE user_word_id = $1 AND skill = $2 AND target_form = $3
  AND provisional_strength = 0
  AND verified_positive_weight = 0
  AND verified_negative_weight = 0;

-- name: GetWordMastery :one
SELECT * FROM word_mastery
WHERE user_word_id = $1 AND skill = $2 AND target_form = $3;

-- name: GetWordMasteryForWord :many
SELECT * FROM word_mastery
WHERE user_word_id = $1
ORDER BY skill, target_form;

-- name: UpdateWordMastery :one
UPDATE word_mastery
SET
  verified_positive_weight = $4,
  verified_negative_weight = $5,
  mastery_probability      = $6,
  verification_count      = verification_count + 1,
  last_evidence_at        = $7,
  model_version           = $8,
  updated_at              = NOW()
WHERE user_word_id = $1 AND skill = $2 AND target_form = $3
RETURNING *;

-- name: InsertEvidenceEvent :one
-- mastery_after snapshots the composite score as of this event (see
-- migration 00007). Nullable in the schema for pre-00007 rows, but every
-- write from here on sets it -- SubmitAnswer already has the value in hand.
INSERT INTO evidence_events (
    user_word_id, review_card_id, skill, source, target_form,
    outcome, weight, latency_ms, source_id, metadata, mastery_after,
    submitted_answer
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
RETURNING *;

-- name: UpdateUserWordMasteryCache :one
UPDATE user_words
SET mastery_score = $3, status = $4
WHERE id = $1 AND user_id = $2
RETURNING *;
