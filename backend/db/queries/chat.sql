-- name: InsertChatMessage :one
INSERT INTO chat_messages (thread_id, role, content, text_id)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: ListChatMessages :many
SELECT * FROM chat_messages
WHERE thread_id = $1
ORDER BY created_at ASC, id ASC;
