-- +goose NO TRANSACTION
-- +goose Up
-- Squashed from the dev-only migrations 00004_thread_shares, 00005_text_token_
-- audio_timings_token_id_idx, 00006_user_native_language,
-- 00007_backfill_user_native_language, 00008_text_language_confirmation and
-- 00009_text_language_candidates. Prod was on 00003 when they were folded.
--
-- NO TRANSACTION is required by CREATE INDEX CONCURRENTLY below, so every
-- statement is idempotent: a failure part-way can be fixed and re-run.

-- From 00004_thread_shares.sql
-- A link grants access only to a preview and an explicit copy operation.
-- Revocation keeps the row for audit and invalidates the URL immediately.
CREATE TABLE IF NOT EXISTS thread_shares (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    thread_id UUID NOT NULL REFERENCES threads(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    revoked_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX IF NOT EXISTS thread_shares_one_active_per_thread
    ON thread_shares (thread_id) WHERE revoked_at IS NULL;

-- A learner imports a particular share at most once, including under retries.
CREATE TABLE IF NOT EXISTS thread_share_imports (
    share_id UUID NOT NULL REFERENCES thread_shares(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    thread_id UUID NOT NULL REFERENCES threads(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (share_id, user_id),
    UNIQUE (thread_id)
);

-- From 00005_text_token_audio_timings_token_id_idx.sql
-- Each deleted text token triggers a foreign-key lookup in this table. The
-- existing (track_id, text_token_id) key cannot serve a lookup by token ID
-- alone, making deletion of thousands of provisioned welcome copies scan the
-- entire timings table once per token. Build online because the table can be
-- large in production and reading/playback must continue during rollout.
CREATE INDEX CONCURRENTLY IF NOT EXISTS text_token_audio_timings_token_id_idx
    ON text_token_audio_timings (text_token_id);

-- From 00006_user_native_language.sql
-- Expand: person-level native ("I speak") language, replacing the
-- workspace-wide course's target_language as the source of the gloss language
-- for new texts. Additive only; user_active_course stays until a later
-- contract migration.
ALTER TABLE users
    ADD COLUMN IF NOT EXISTS native_language TEXT NOT NULL DEFAULT 'en';

-- From 00007_backfill_user_native_language.sql
-- Backfill: a learner on course (language -> target_language) reads glosses in
-- target_language, so that is their native language. Idempotent; rows already
-- set to something other than the column default are left alone.
UPDATE users u
SET native_language = c.target_language
FROM user_active_course c
WHERE c.user_id = u.id
  AND u.native_language = 'en'
  AND c.target_language <> 'en';

-- From 00008_text_language_confirmation.sql
-- When audio language detection is below the confidence cutoff the worker
-- stores the transcript but pauses before formatting and asks the learner what
-- language is spoken. detected_language is the provider's guess (pre-selected
-- in the prompt); the flag clears when the learner answers.
ALTER TABLE texts
    ADD COLUMN IF NOT EXISTS detected_language TEXT,
    ADD COLUMN IF NOT EXISTS language_confirmation_pending BOOLEAN NOT NULL DEFAULT FALSE;

-- From 00009_text_language_candidates.sql
-- Persist the provider's ranked language choices for a pending prompt.
ALTER TABLE texts
    ADD COLUMN IF NOT EXISTS detected_language_candidates TEXT[] NOT NULL DEFAULT '{}';

-- +goose Down
-- Reverse 00009_text_language_candidates.sql
ALTER TABLE texts DROP COLUMN IF EXISTS detected_language_candidates;

-- Reverse 00008_text_language_confirmation.sql
ALTER TABLE texts
    DROP COLUMN IF EXISTS language_confirmation_pending,
    DROP COLUMN IF EXISTS detected_language;

-- 00007's backfill is data-only; nothing to undo.

-- Reverse 00006_user_native_language.sql
ALTER TABLE users DROP COLUMN IF EXISTS native_language;

-- Reverse 00005_text_token_audio_timings_token_id_idx.sql
DROP INDEX CONCURRENTLY IF EXISTS text_token_audio_timings_token_id_idx;

-- Reverse 00004_thread_shares.sql
DROP TABLE IF EXISTS thread_share_imports;
DROP TABLE IF EXISTS thread_shares;
