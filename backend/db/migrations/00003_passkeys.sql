-- +goose Up
CREATE TABLE passkey_credentials (
    credential_id BYTEA PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    credential_data JSONB NOT NULL,
    name TEXT NOT NULL DEFAULT 'Passkey' CHECK (char_length(name) BETWEEN 1 AND 80),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_used_at TIMESTAMPTZ
);
CREATE INDEX passkey_credentials_user_id ON passkey_credentials (user_id);

-- +goose Down
DROP TABLE IF EXISTS passkey_credentials;
