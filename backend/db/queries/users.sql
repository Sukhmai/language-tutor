-- name: CreateUser :one
INSERT INTO users DEFAULT VALUES
RETURNING *;

-- name: CreateCredential :one
INSERT INTO credentials (user_id, type, credential_data)
VALUES ($1, $2, $3)
RETURNING *;

-- name: GetCredentialByTypeAndSub :one
SELECT * FROM credentials
WHERE type = sqlc.arg(cred_type)::credential_type
  AND credential_data->>'sub' = sqlc.arg(sub)::text;

-- name: UpsertActiveCourse :one
INSERT INTO user_active_course (user_id, language, target_language, updated_at)
VALUES ($1, $2, $3, NOW())
ON CONFLICT (user_id) DO UPDATE
SET language = EXCLUDED.language,
    target_language = EXCLUDED.target_language,
    updated_at = NOW()
RETURNING *;

-- name: GetActiveCourse :one
SELECT * FROM user_active_course WHERE user_id = $1;
