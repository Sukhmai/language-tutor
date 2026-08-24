-- FSRS scheduling state is deliberately separate from mastery/evidence state.

-- name: UpsertReviewCard :one
INSERT INTO review_cards (user_word_id, skill, target_form)
VALUES ($1, $2, $3)
ON CONFLICT (user_word_id, skill, target_form) DO UPDATE
SET updated_at = review_cards.updated_at
RETURNING *;

-- name: GetReviewCard :one
SELECT rc.*
FROM review_cards rc
JOIN user_words uw ON uw.id = rc.user_word_id
WHERE rc.id = $1 AND uw.user_id = $2;

-- name: GetDueReviewCards :many
SELECT rc.*
FROM review_cards rc
JOIN user_words uw ON uw.id = rc.user_word_id
WHERE uw.user_id = $1
  AND uw.language = $2
  AND rc.phase IN ('inferred', 'active')
  AND rc.next_review_at <= NOW()
ORDER BY rc.next_review_at ASC, rc.id ASC
LIMIT $3;

-- name: GetNewReviewCards :many
SELECT rc.*
FROM review_cards rc
JOIN user_words uw ON uw.id = rc.user_word_id
WHERE uw.user_id = $1
  AND uw.language = $2
  AND rc.phase = 'new'
ORDER BY rc.created_at ASC, rc.id ASC
LIMIT $3;

-- name: CountAvailableReviewCards :one
-- The practice badge and completion recap need only this aggregate. Keep it
-- separate from GetDueReviewCards/GetNewReviewCards so they never pay to load
-- word rows, contexts, translations, or distractor candidates just to count.
SELECT COUNT(*)::int
FROM review_cards rc
JOIN user_words uw ON uw.id = rc.user_word_id
WHERE uw.user_id = $1
  AND uw.language = $2
  AND (
    rc.phase = 'new'
    OR (rc.phase IN ('inferred', 'active') AND rc.next_review_at <= NOW())
  );

-- name: GetReviewForecast :many
-- Aggregate scheduled cards into the learner's calendar days. Cards already
-- overdue are part of today rather than disappearing before the horizon.
WITH bounds AS (
  SELECT
    (((NOW() AT TIME ZONE sqlc.arg(timezone)::text)::date)::timestamp
      AT TIME ZONE sqlc.arg(timezone)::text) AS start_at,
    (((NOW() AT TIME ZONE sqlc.arg(timezone)::text)::date
      + sqlc.arg(days)::int)::timestamp
      AT TIME ZONE sqlc.arg(timezone)::text) AS end_at,
    (NOW() AT TIME ZONE sqlc.arg(timezone)::text)::date AS today
)
SELECT
  to_char(
    CASE
      WHEN rc.next_review_at < bounds.start_at THEN bounds.today
      ELSE (rc.next_review_at AT TIME ZONE sqlc.arg(timezone)::text)::date
    END,
    'YYYY-MM-DD'
  ) AS review_date,
  uw.status,
  rc.next_review_mode,
  COUNT(*)::int AS card_count
FROM review_cards rc
JOIN user_words uw ON uw.id = rc.user_word_id
CROSS JOIN bounds
WHERE uw.user_id = sqlc.arg(user_id)
  AND uw.language = sqlc.arg(language)
  AND rc.phase IN ('inferred', 'active')
  AND rc.next_review_at IS NOT NULL
  AND rc.next_review_at < bounds.end_at
GROUP BY 1, 2, 3
ORDER BY 1, 2, 3;

-- name: SeedProvisionalReviewCards :execrows
-- One verification card per lemma, not per seeded lexeme. The probe showed a
-- bare spelling, so "do you know this word?" is a lemma-level question;
-- callers pass only the primary lexeme's user_word (see
-- ListProbeOwnedWordRanks). Fanning cards out would put several
-- near-identical prompts for one spelling in the queue, off one answer.
--
-- Keyed by user_word_id rather than lemma for the same reason as
-- SeedWordMasteryPriors: a lemma join would also schedule the other POS the
-- reader saved from text.
INSERT INTO review_cards (
    user_word_id, skill, target_form, phase, next_review_at, next_review_mode
)
SELECT uw.id, 'lemma_recall', '', 'inferred', s.next_review_at, s.next_review_mode
FROM unnest(sqlc.arg(user_word_ids)::uuid[]) WITH ORDINALITY AS w(user_word_id, ord)
JOIN unnest(sqlc.arg(next_review_ats)::timestamptz[]) WITH ORDINALITY AS d(next_review_at, ord) USING (ord)
JOIN unnest(sqlc.arg(next_review_modes)::text[]) WITH ORDINALITY AS m(next_review_mode, ord) USING (ord)
JOIN LATERAL (SELECT d.next_review_at, m.next_review_mode) AS s ON TRUE
JOIN user_words uw ON uw.id = w.user_word_id
ON CONFLICT (user_word_id, skill, target_form) DO NOTHING;

-- name: UpdateReviewCard :one
UPDATE review_cards
SET
  phase            = $3,
  next_review_at   = $4,
  stability        = $5,
  difficulty       = $6,
  fsrs_state       = $7,
  reps             = $8,
  lapses           = $9,
  scheduled_days   = $10,
  last_reviewed_at = $11,
  next_review_mode = $12,
  updated_at       = NOW()
WHERE id = $1 AND user_word_id = $2
RETURNING *;

-- name: UpdateUserWordScheduleCache :one
UPDATE user_words
SET next_review_at = $3, next_review_mode = $4
WHERE id = $1 AND user_id = $2
RETURNING *;
