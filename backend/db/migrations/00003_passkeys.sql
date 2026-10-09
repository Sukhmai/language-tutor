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

-- Meaning-unit alignment for each sentence translation: a JSON array of
-- {token_start, token_end, target_start, target_end}. Additive; existing rows
-- keep '[]', which readers treat as "no alignment" and fall back to the whole
-- translation.
ALTER TABLE text_sentence_translations
    ADD COLUMN chunks JSONB NOT NULL DEFAULT '[]'::jsonb;

-- +goose Down
ALTER TABLE text_sentence_translations DROP COLUMN IF EXISTS chunks;
DROP TABLE IF EXISTS passkey_credentials;
