-- Mastery is an evidence-derived estimate, independent of FSRS scheduling.

-- name: UpsertWordMasteryBase :one
INSERT INTO word_mastery (user_word_id, skill, target_form)
VALUES ($1, $2, $3)
ON CONFLICT (user_word_id, skill, target_form) DO UPDATE
SET updated_at = word_mastery.updated_at
RETURNING *;

-- name: SeedWordMasteryPriors :execrows
-- Keyed by user_word_id, not lemma. user_words is unique by lexeme, not by
-- lemma, so a lemma join would also overwrite the other POS the reader saved
-- from text -- a hand-saved "bajo" the noun would silently inherit the
-- lemma's probe prior.
-- Callers pass exactly the probe-owned rows (see ListProbeOwnedWordRanks).
-- Note this drops the user_id predicate the lemma join carried, so the ids
-- MUST come from a user-scoped query -- there is no ownership check here.
INSERT INTO word_mastery (
    user_word_id, skill, target_form,
    provisional_probability, provisional_strength,
    mastery_probability, model_version
)
SELECT uw.id, 'meaning_recognition', '', s.probability, s.strength,
       s.probability, 'probe-v1'
FROM unnest(sqlc.arg(user_word_ids)::uuid[]) WITH ORDINALITY AS w(user_word_id, ord)
JOIN unnest(sqlc.arg(probabilities)::float8[]) WITH ORDINALITY AS p(probability, ord) USING (ord)
JOIN unnest(sqlc.arg(strengths)::float8[]) WITH ORDINALITY AS st(strength, ord) USING (ord)
JOIN LATERAL (SELECT p.probability, st.strength) AS s ON TRUE
JOIN user_words uw ON uw.id = w.user_word_id
ON CONFLICT (user_word_id, skill, target_form) DO UPDATE SET
  provisional_probability = EXCLUDED.provisional_probability,
  provisional_strength    = EXCLUDED.provisional_strength,
  mastery_probability     = CASE
    WHEN word_mastery.verified_positive_weight + word_mastery.verified_negative_weight = 0
      THEN EXCLUDED.provisional_probability
    ELSE (
      EXCLUDED.provisional_probability * EXCLUDED.provisional_strength
      + word_mastery.verified_positive_weight
    ) / (
      EXCLUDED.provisional_strength
      + word_mastery.verified_positive_weight
      + word_mastery.verified_negative_weight
    )
  END,
  model_version = EXCLUDED.model_version,
  updated_at = NOW();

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

-- name: RefreshUserWordCachesFromMastery :execrows
-- Keyed by user_word_id for the same reason as SeedWordMasteryPriors.
UPDATE user_words uw
SET mastery_score = wm.mastery_probability,
    status = CASE
      WHEN wm.mastery_probability >= 0.9 THEN 'known'
      WHEN wm.mastery_probability >= 0.75 THEN 'strong'
      WHEN wm.mastery_probability >= 0.60 THEN 'familiar'
      ELSE 'learning'
    END
FROM word_mastery wm
JOIN unnest(sqlc.arg(user_word_ids)::uuid[]) AS w(user_word_id) ON TRUE
WHERE uw.id = w.user_word_id
  AND wm.user_word_id = uw.id
  AND wm.skill = 'meaning_recognition'
  AND wm.target_form = '';
