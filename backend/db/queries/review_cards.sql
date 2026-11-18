-- FSRS scheduling state is deliberately separate from mastery/evidence state.

-- name: GetActivePracticeSession :one
SELECT *
FROM practice_sessions
WHERE user_id = $1 AND language = $2 AND status = 'active'
ORDER BY created_at DESC
LIMIT 1;

-- name: GetPracticeSessionItems :many
SELECT *
FROM practice_session_items
WHERE session_id = $1
ORDER BY position ASC;

-- name: CreatePracticeSession :one
INSERT INTO practice_sessions (
    user_id, language, anchor_text_id, anchor_title, total_items
)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: CreatePracticeSessionItem :one
INSERT INTO practice_session_items (
    session_id, position, review_card_id, section, was_new, card_payload,
    item_type, production_attempt_id
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: CompletePracticeSessionItem :one
UPDATE practice_session_items psi
SET completed_at = NOW()
FROM practice_sessions ps
WHERE psi.id = $1
  AND psi.session_id = ps.id
  AND ps.user_id = $2
  AND psi.review_card_id = $3
  AND psi.completed_at IS NULL
RETURNING psi.session_id;

-- name: CompletePracticeSessionIfFinished :exec
UPDATE practice_sessions ps
SET status = 'completed', completed_at = NOW()
WHERE ps.id = $1
  AND ps.status = 'active'
  AND NOT EXISTS (
      SELECT 1
      FROM practice_session_items psi
      WHERE psi.session_id = ps.id AND psi.completed_at IS NULL
  );

-- name: CountNewPracticeItemsToday :one
SELECT COUNT(*)::int
FROM practice_session_items psi
JOIN practice_sessions ps ON ps.id = psi.session_id
WHERE ps.user_id = $1
  AND ps.language = $2
  AND psi.was_new
  AND psi.created_at >= date_trunc('day', NOW());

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
