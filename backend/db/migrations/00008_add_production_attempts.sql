-- +goose Up
CREATE TABLE production_attempts (
    id                    UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id            UUID        NOT NULL REFERENCES practice_sessions(id) ON DELETE CASCADE,
    user_id               UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    user_word_id          UUID        NOT NULL REFERENCES user_words(id) ON DELETE CASCADE,
    language              TEXT        NOT NULL,
    feedback_language     TEXT        NOT NULL DEFAULT 'en',
    target_lemma          TEXT        NOT NULL,
    target_translation    TEXT        NOT NULL,
    source_sentence       TEXT        NOT NULL DEFAULT '',
    answer                TEXT        NOT NULL DEFAULT '',
    status                TEXT        NOT NULL DEFAULT 'draft'
                                      CHECK (status IN ('draft', 'queued', 'grading', 'graded', 'failed', 'skipped')),
    target_use_outcome    DOUBLE PRECISION CHECK (target_use_outcome BETWEEN 0 AND 1),
    task_fulfilled        BOOLEAN,
    detail_bonus          BOOLEAN     NOT NULL DEFAULT FALSE,
    ambition_bonus        BOOLEAN     NOT NULL DEFAULT FALSE,
    total_points          SMALLINT    CHECK (total_points BETWEEN 0 AND 5),
    feedback              TEXT        NOT NULL DEFAULT '',
    correction            TEXT        NOT NULL DEFAULT '',
    evidence              JSONB       NOT NULL DEFAULT '{}',
    model                 TEXT        NOT NULL DEFAULT '',
    prompt_version        TEXT        NOT NULL DEFAULT 'production-grade-v1',
    failure_message       TEXT,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    submitted_at          TIMESTAMPTZ,
    graded_at             TIMESTAMPTZ
);

CREATE INDEX production_attempts_user_created_at
    ON production_attempts (user_id, created_at DESC);

ALTER TABLE practice_session_items
    ADD COLUMN item_type TEXT NOT NULL DEFAULT 'review'
        CHECK (item_type IN ('review', 'production')),
    ADD COLUMN production_attempt_id UUID REFERENCES production_attempts(id) ON DELETE SET NULL;

ALTER TABLE practice_session_items
    DROP CONSTRAINT practice_session_items_section_check,
    ADD CONSTRAINT practice_session_items_section_check
        CHECK (section IN ('warmup', 'focus', 'production', 'transfer')),
    ADD CONSTRAINT practice_session_items_target_check CHECK (
        (item_type = 'review' AND review_card_id IS NOT NULL AND production_attempt_id IS NULL)
        OR
        (item_type = 'production' AND review_card_id IS NULL AND production_attempt_id IS NOT NULL)
    );

CREATE UNIQUE INDEX practice_session_items_production_attempt_key
    ON practice_session_items (production_attempt_id)
    WHERE production_attempt_id IS NOT NULL;

-- One successful worker completion may produce at most one mastery event.
CREATE UNIQUE INDEX evidence_events_one_production_attempt
    ON evidence_events (source, source_id)
    WHERE source = 'free_composition';

-- +goose Down
DROP INDEX IF EXISTS evidence_events_one_production_attempt;
DROP INDEX IF EXISTS practice_session_items_production_attempt_key;
ALTER TABLE practice_session_items
    DROP CONSTRAINT practice_session_items_target_check,
    DROP CONSTRAINT practice_session_items_section_check,
    ADD CONSTRAINT practice_session_items_section_check
        CHECK (section IN ('warmup', 'focus', 'transfer')),
    DROP COLUMN production_attempt_id,
    DROP COLUMN item_type;
DROP TABLE IF EXISTS production_attempts;
