-- +goose Up
CREATE TABLE practice_sessions (
    id             UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id        UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    language       TEXT        NOT NULL,
    status         TEXT        NOT NULL DEFAULT 'active'
                               CHECK (status IN ('active', 'completed')),
    anchor_text_id UUID        REFERENCES texts(id) ON DELETE SET NULL,
    anchor_title   TEXT        NOT NULL DEFAULT '',
    total_items    INT         NOT NULL CHECK (total_items > 0),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    completed_at   TIMESTAMPTZ
);

-- A reload resumes the one active session instead of minting another roster.
CREATE UNIQUE INDEX practice_sessions_one_active_per_language
    ON practice_sessions (user_id, language)
    WHERE status = 'active';

CREATE INDEX practice_sessions_user_created_at
    ON practice_sessions (user_id, created_at DESC);

CREATE TABLE practice_session_items (
    id              UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id      UUID        NOT NULL REFERENCES practice_sessions(id) ON DELETE CASCADE,
    position        INT         NOT NULL CHECK (position >= 0),
    review_card_id  UUID        REFERENCES review_cards(id) ON DELETE SET NULL,
    section         TEXT        NOT NULL CHECK (section IN ('warmup', 'focus', 'transfer')),
    was_new         BOOLEAN     NOT NULL DEFAULT FALSE,
    -- The prompt is a server-owned snapshot of the exact answer-safe ReviewCard
    -- returned to the learner. Authoritative rows are still used for grading.
    card_payload    JSONB       NOT NULL,
    completed_at    TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (session_id, position),
    UNIQUE (session_id, review_card_id)
);

CREATE INDEX practice_session_items_session_position
    ON practice_session_items (session_id, position);

-- +goose Down
DROP TABLE IF EXISTS practice_session_items;
DROP TABLE IF EXISTS practice_sessions;
