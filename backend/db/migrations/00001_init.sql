-- +goose Up
CREATE TABLE texts (
    id              UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    content         TEXT        NOT NULL,
    language        TEXT        NOT NULL DEFAULT 'es',
    target_language TEXT        NOT NULL DEFAULT 'en',
    analyzed_at     TIMESTAMPTZ,
    translated_at   TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX ON texts (created_at, id);

-- One row per analyzed token. Populated once by the worker when analysis
-- completes; texts.analyzed_at is set in the same transaction as the last
-- insert here so "analyzed" is atomic from the API's point of view.
CREATE TABLE text_tokens (
    id           UUID             PRIMARY KEY DEFAULT gen_random_uuid(),
    text_id      UUID             NOT NULL REFERENCES texts(id) ON DELETE CASCADE,
    position     INT              NOT NULL,
    surface      TEXT             NOT NULL,
    lemma        TEXT             NOT NULL,
    pos          TEXT             NOT NULL,
    tense        TEXT             NOT NULL DEFAULT '',
    mood         TEXT             NOT NULL DEFAULT '',
    person       TEXT             NOT NULL DEFAULT '',
    number       TEXT             NOT NULL DEFAULT '',
    frequency    DOUBLE PRECISION NOT NULL DEFAULT 0,
    frequency_rank INT            NOT NULL DEFAULT 0,
    translation      TEXT             NOT NULL DEFAULT '',
    alt_translations TEXT[]           NOT NULL DEFAULT '{}',
    start_offset INT              NOT NULL,
    end_offset   INT              NOT NULL
);

CREATE INDEX ON text_tokens (text_id, position);

-- Lemma-level frequency dictionary, seeded offline from a preprocessing
-- script (see analyzer/scripts/build_frequency_dict.py). One row per
-- (language, lemma); looked up in batch by the worker after each
-- analyzer call.
CREATE TABLE lemma_frequencies (
    language  TEXT             NOT NULL,
    lemma     TEXT             NOT NULL,
    frequency DOUBLE PRECISION NOT NULL,
    rank      INT              NOT NULL,
    PRIMARY KEY (language, lemma)
);

-- +goose Down
DROP TABLE lemma_frequencies;
DROP TABLE text_tokens;
DROP TABLE texts;
