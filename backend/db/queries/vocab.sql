-- name: UpsertUserWord :one
INSERT INTO user_words (user_id, language, lemma)
VALUES ($1, $2, $3)
ON CONFLICT (user_id, language, lemma) DO UPDATE SET language = EXCLUDED.language
RETURNING *;

-- name: InsertWordContext :exec
INSERT INTO word_contexts (user_word_id, text_id, start_offset, end_offset, snippet)
VALUES ($1, $2, $3, $4, $5);

-- name: DeleteUserWord :execrows
DELETE FROM user_words
WHERE user_id = $1 AND language = $2 AND lemma = $3;

-- name: GetUserWordsByLemmas :many
SELECT * FROM user_words
WHERE user_id = $1 AND language = $2 AND lemma = ANY(@lemmas::text[]);

-- name: GetLemmaFrequency :one
SELECT frequency, rank FROM lemma_frequencies
WHERE language = $1 AND lemma = $2;

-- name: GetTextToken :one
SELECT * FROM text_tokens
WHERE text_id = $1 AND position = $2;

-- name: GetLearningLemmas :many
-- Target words to weave into a generated chat reply: lemmas the user has
-- explicitly marked as mid-progress for this language, most recent first.
SELECT lemma FROM user_words
WHERE user_id = $1 AND language = $2 AND status = 'learning'
ORDER BY created_at DESC
LIMIT $3;

-- name: GetKnownFrequencyCeiling :one
-- Soft frequency-rank ceiling: the rank of the least-frequent (highest
-- rank number) lemma the user currently knows, used to steer chat
-- vocabulary difficulty. 0 when the user has no known words yet
-- (brand-new user, or no known-word ranks found), same "unranked"
-- convention as Token.frequency_rank; callers fall back to a fixed
-- baseline rank.
SELECT COALESCE(MAX(lf.rank), 0)::int AS ceiling_rank
FROM user_words uw
JOIN lemma_frequencies lf ON lf.language = uw.language AND lf.lemma = uw.lemma
WHERE uw.user_id = $1 AND uw.language = $2 AND uw.status = 'known';

-- name: ListUserWords :many
SELECT *
FROM user_words
WHERE
  user_id = @user_id
  AND (
    sqlc.narg('cursor_time')::timestamptz IS NULL
    OR (created_at, id) < (sqlc.narg('cursor_time')::timestamptz, sqlc.narg('cursor_id')::uuid)
  )
ORDER BY created_at DESC, id DESC
LIMIT @page_size;

-- name: GetDueReviewWords :many
-- Words already exposed at least once (reps > 0) that are due for another
-- review now, soonest-due first.
SELECT * FROM user_words
WHERE user_id = $1 AND language = $2 AND reps > 0 AND next_review_at <= now()
ORDER BY next_review_at ASC
LIMIT $3;

-- name: GetNewWords :many
-- Never-reviewed words (reps = 0), oldest-saved first -- these are the
-- "first exposure" cards capped separately from due reviews (see
-- ListDueWordsRequest.new_limit).
SELECT * FROM user_words
WHERE user_id = $1 AND language = $2 AND reps = 0
ORDER BY created_at ASC
LIMIT $3;

-- name: GetLatestWordContexts :many
-- One (most recent) context per user_word, batched for rendering a page of
-- review cards in a single query.
SELECT DISTINCT ON (user_word_id) *
FROM word_contexts
WHERE user_word_id = ANY(@user_word_ids::uuid[])
ORDER BY user_word_id, created_at DESC;

-- name: GetLatestWordContext :one
-- Single-word counterpart to GetLatestWordContexts, used when checking one
-- submitted answer against the surface form it was shown from.
SELECT * FROM word_contexts
WHERE user_word_id = $1
ORDER BY created_at DESC
LIMIT 1;

-- name: GetUserWord :one
SELECT * FROM user_words
WHERE id = $1 AND user_id = $2;

-- name: UpdateUserWordReview :one
UPDATE user_words
SET
  stability        = $3,
  difficulty       = $4,
  next_review_at   = $5,
  reps             = $6,
  lapses           = $7,
  fsrs_state       = $8,
  scheduled_days   = $9,
  last_reviewed_at = $10,
  mastery_score    = $11,
  status           = $12
WHERE id = $1 AND user_id = $2
RETURNING *;

-- name: InsertReviewEvent :exec
INSERT INTO review_events (user_word_id, recall_type, outcome, latency_ms)
VALUES ($1, $2, $3, $4);
