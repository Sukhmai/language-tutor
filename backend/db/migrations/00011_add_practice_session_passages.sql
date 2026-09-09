-- +goose Up
-- One row per distinct source passage a set drew cards from, capturing the
-- learner's known-share of that passage at the moment the set was composed.
-- The hub's "Passages in rotation" section renders "72% -> 77% known" as a
-- delta, and known-share is computed live from text_tokens + user_words, so
-- the *previous* value has to be snapshotted here rather than recomputed.
CREATE TABLE practice_session_passages (
    session_id         UUID             NOT NULL REFERENCES practice_sessions(id) ON DELETE CASCADE,
    text_id            UUID             NOT NULL REFERENCES texts(id) ON DELETE CASCADE,
    known_share_before DOUBLE PRECISION NOT NULL DEFAULT 0
                                        CHECK (known_share_before BETWEEN 0 AND 1),
    created_at         TIMESTAMPTZ      NOT NULL DEFAULT NOW(),
    PRIMARY KEY (session_id, text_id)
);

CREATE INDEX practice_session_passages_text_id
    ON practice_session_passages (text_id);

-- +goose Down
DROP TABLE IF EXISTS practice_session_passages;
