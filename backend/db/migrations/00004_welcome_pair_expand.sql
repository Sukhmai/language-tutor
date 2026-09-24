-- +goose Up
-- Expand welcome provisioning to carry the directional course key. The old
-- user-only primary key remains until 00006, so this migration is safe before
-- the pair-aware application rollout.
ALTER TABLE welcome_provisions ADD COLUMN language TEXT NOT NULL DEFAULT 'es';
ALTER TABLE welcome_provisions ADD COLUMN target_language TEXT NOT NULL DEFAULT 'en';
CREATE UNIQUE INDEX welcome_provisions_pair_identity
    ON welcome_provisions (user_id, language, target_language);

-- +goose Down
DROP INDEX IF EXISTS welcome_provisions_pair_identity;
ALTER TABLE welcome_provisions DROP COLUMN IF EXISTS target_language;
ALTER TABLE welcome_provisions DROP COLUMN IF EXISTS language;
