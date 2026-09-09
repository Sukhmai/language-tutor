-- +goose Up
CREATE TABLE text_sentence_translations (
    id                  UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    text_id             UUID        NOT NULL REFERENCES texts(id) ON DELETE CASCADE,
    position            INTEGER     NOT NULL,
    source_start_offset INTEGER     NOT NULL,
    source_end_offset   INTEGER     NOT NULL,
    token_start         INTEGER     NOT NULL,
    token_end           INTEGER     NOT NULL,
    source_text         TEXT        NOT NULL,
    translation         TEXT        NOT NULL,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (text_id, position),
    CHECK (source_start_offset >= 0),
    CHECK (source_end_offset > source_start_offset),
    CHECK (token_end >= token_start)
);

CREATE INDEX text_sentence_translations_token_range_idx
    ON text_sentence_translations (text_id, token_start, token_end);

-- +goose Down
DROP TABLE text_sentence_translations;
