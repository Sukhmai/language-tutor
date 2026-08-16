-- name: CreateText :one
INSERT INTO texts (user_id, thread_id, content, language, target_language, source, url)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: UpdateTextContent :exec
UPDATE texts SET content = $1 WHERE id = $2;

-- name: GetText :one
SELECT * FROM texts
WHERE id = $1 AND user_id = $2;

-- name: GetTextByID :one
-- Unscoped lookup for internal worker use, where ownership was already
-- established at submission time and no caller identity is in scope.
SELECT * FROM texts
WHERE id = $1;

-- name: ListTexts :many
SELECT *
FROM texts
WHERE
  user_id = @user_id
  AND (
    sqlc.narg('cursor_time')::timestamptz IS NULL
    OR (created_at, id) < (sqlc.narg('cursor_time')::timestamptz, sqlc.narg('cursor_id')::uuid)
  )
ORDER BY created_at DESC, id DESC
LIMIT @page_size;

-- name: GetTextTokens :many
SELECT *
FROM text_tokens
WHERE text_id = $1
ORDER BY position ASC;

-- name: GetTextTokensForTexts :many
SELECT *
FROM text_tokens
WHERE text_id = ANY(@text_ids::uuid[])
ORDER BY text_id, position ASC;

-- name: DeleteTextTokens :exec
DELETE FROM text_tokens
WHERE text_id = $1;

-- name: InsertTextToken :exec
INSERT INTO text_tokens (
  text_id, position, surface, lemma, pos, tense, mood, person, number,
  frequency, frequency_rank, translation, alt_translations, start_offset, end_offset
) VALUES (
  $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15
);

-- name: MarkTextAnalyzed :exec
UPDATE texts
SET analyzed_at = NOW()
WHERE id = $1;

-- name: MarkTextTranslated :exec
UPDATE texts SET translated_at = NOW() WHERE id = $1;

-- name: UpdateTokenTranslation :exec
UPDATE text_tokens
SET translation = $1, alt_translations = $2
WHERE text_id = $3 AND position = $4;
