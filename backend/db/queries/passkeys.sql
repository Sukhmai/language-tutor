-- name: GetPasskeyByID :one
SELECT * FROM passkey_credentials WHERE credential_id = $1;

-- name: GetPasskeyByIDForUpdate :one
SELECT * FROM passkey_credentials WHERE credential_id = $1 FOR UPDATE;

-- name: ListPasskeysByUser :many
SELECT * FROM passkey_credentials WHERE user_id = $1 ORDER BY created_at, credential_id;

-- name: CreatePasskey :one
INSERT INTO passkey_credentials (credential_id, user_id, credential_data, name)
VALUES ($1, $2, $3, $4) RETURNING *;

-- name: UpdatePasskeyAfterLogin :execrows
UPDATE passkey_credentials SET credential_data = $2, last_used_at = now()
WHERE credential_id = $1;

-- name: RenamePasskey :one
UPDATE passkey_credentials SET name = $3
WHERE credential_id = $1 AND user_id = $2 RETURNING *;

-- name: DeletePasskey :execrows
DELETE FROM passkey_credentials WHERE credential_id = $1 AND user_id = $2;

-- name: CountPasskeysByUser :one
SELECT count(*) FROM passkey_credentials WHERE user_id = $1;

-- name: CountGoogleCredentialsByUser :one
SELECT count(*) FROM credentials WHERE user_id = $1 AND type = 'google';

-- name: DeleteGoogleCredentialsByUser :execrows
DELETE FROM credentials WHERE user_id = $1 AND type = 'google';
