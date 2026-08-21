-- name: CreateThread :one
INSERT INTO threads (user_id, kind, language, target_language, parent_thread_id)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: GetThread :one
SELECT * FROM threads
WHERE id = $1 AND user_id = $2 AND kind = $3;

-- name: GetThreadByID :one
SELECT * FROM threads
WHERE id = $1 AND user_id = $2;

-- name: SetThreadTitle :exec
UPDATE threads SET title = $2 WHERE id = $1;

-- name: GetSourceTextForThread :one
SELECT * FROM texts
WHERE thread_id = $1 AND user_id = $2 AND source IN ('paste', 'youtube')
ORDER BY created_at ASC, id ASC
LIMIT 1;

-- name: TouchThread :exec
UPDATE threads
SET last_activity_at = NOW()
WHERE id = $1;

-- name: ListThreads :many
SELECT *
FROM threads
WHERE
  user_id = @user_id
  AND (
    sqlc.narg('cursor_time')::timestamptz IS NULL
    OR (last_activity_at, id) < (sqlc.narg('cursor_time')::timestamptz, sqlc.narg('cursor_id')::uuid)
  )
ORDER BY last_activity_at DESC, id DESC
LIMIT @page_size;

-- name: GetLatestTextsForThreads :many
-- One row per thread_id: the most recent texts row belonging to it. Used to
-- compute the sidebar preview for kind='text' threads (and to resolve the
-- text_id a kind='text' thread wraps, since it's always exactly one).
SELECT DISTINCT ON (thread_id) *
FROM texts
WHERE thread_id = ANY(@thread_ids::uuid[])
ORDER BY thread_id, created_at DESC;

-- name: GetLatestChatMessagesForThreads :many
-- One row per thread_id: the most recent chat_messages row belonging to it.
-- Used to compute the sidebar preview for kind='chat' threads.
SELECT DISTINCT ON (thread_id) *
FROM chat_messages
WHERE thread_id = ANY(@thread_ids::uuid[])
ORDER BY thread_id, created_at DESC;
