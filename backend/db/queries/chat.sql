-- name: CreateChatSession :one
INSERT INTO chat_sessions (user_id, language, target_language)
VALUES ($1, $2, $3)
RETURNING *;

-- name: GetChatSession :one
SELECT * FROM chat_sessions
WHERE id = $1 AND user_id = $2;

-- name: InsertChatMessage :one
INSERT INTO chat_messages (session_id, role, content, text_id)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: ListChatMessages :many
SELECT * FROM chat_messages
WHERE session_id = $1
ORDER BY created_at ASC, id ASC;
