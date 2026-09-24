-- +goose Up
-- The application now claims welcome lessons by course. Remove the legacy
-- user-only key so each user can receive one lesson for each direction.
ALTER TABLE welcome_provisions DROP CONSTRAINT welcome_provisions_pkey;
DROP INDEX welcome_provisions_pair_identity;
ALTER TABLE welcome_provisions ADD CONSTRAINT welcome_provisions_pkey
    PRIMARY KEY (user_id, language, target_language);

-- +goose Down
-- This rollback can fail after a user has provisions for multiple courses;
-- do not discard those records to force a downgrade.
ALTER TABLE welcome_provisions DROP CONSTRAINT welcome_provisions_pkey;
ALTER TABLE welcome_provisions ADD CONSTRAINT welcome_provisions_pkey PRIMARY KEY (user_id);
CREATE UNIQUE INDEX welcome_provisions_pair_identity
    ON welcome_provisions (user_id, language, target_language);
