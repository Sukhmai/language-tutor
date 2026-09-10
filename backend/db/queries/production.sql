-- name: CreateProductionAttempt :one
INSERT INTO production_attempts (
    session_id, user_id, user_word_id, language, target_lemma,
    target_translation, source_sentence
)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: QueueProductionAttempt :one
UPDATE production_attempts
SET answer = $3, feedback_language = $4, status = 'queued',
    submitted_at = NOW(), failure_message = NULL
WHERE id = $1 AND user_id = $2 AND status = 'draft'
RETURNING *;

-- name: SkipProductionAttempt :one
UPDATE production_attempts
SET status = 'skipped', submitted_at = NOW()
WHERE id = $1 AND user_id = $2 AND status = 'draft'
RETURNING *;

-- name: GetProductionAttempt :one
SELECT *
FROM production_attempts
WHERE id = $1 AND user_id = $2;

-- name: GetProductionAttemptBySession :one
SELECT *
FROM production_attempts
WHERE session_id = $1 AND user_id = $2
LIMIT 1;

-- name: ClaimProductionAttempt :one
UPDATE production_attempts
SET status = 'grading'
WHERE id = $1 AND status IN ('queued', 'grading')
RETURNING *;

-- name: CompleteProductionAttempt :one
UPDATE production_attempts
SET status = 'graded', target_use_outcome = $2, task_fulfilled = $3,
    detail_bonus = $4, ambition_bonus = $5, total_points = $6,
    feedback = $7, correction = $8, evidence = $9, model = $10,
    failure_message = NULL, graded_at = NOW()
WHERE id = $1 AND status = 'grading'
RETURNING *;

-- name: FailProductionAttempt :exec
UPDATE production_attempts
SET status = 'failed', failure_message = $2
WHERE id = $1 AND status IN ('queued', 'grading');

-- name: CompleteProductionSessionItem :one
UPDATE practice_session_items psi
SET completed_at = NOW()
FROM practice_sessions ps
WHERE psi.id = $1
  AND psi.session_id = ps.id
  AND ps.user_id = $2
  AND psi.production_attempt_id = $3
  AND psi.item_type = 'production'
  AND psi.completed_at IS NULL
RETURNING psi.session_id;
