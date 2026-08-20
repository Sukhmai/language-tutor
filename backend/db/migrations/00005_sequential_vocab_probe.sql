-- +goose Up
-- A probe session owns an immutable manifest of the items it issued. The
-- browser submits only opaque item IDs, so responses cannot be substituted
-- with hand-picked dictionary forms.
ALTER TABLE vocab_probe_sessions
    ADD COLUMN completed_at TIMESTAMPTZ;

CREATE TABLE vocab_probe_items (
    id            UUID             PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id    UUID             NOT NULL REFERENCES vocab_probe_sessions(id) ON DELETE CASCADE,
    item_type     TEXT             NOT NULL CHECK (item_type IN ('word', 'pseudoword')),
    lemma_or_form TEXT             NOT NULL,
    difficulty    DOUBLE PRECISION NOT NULL,
    display_order INT              NOT NULL CHECK (display_order >= 0),
    UNIQUE (session_id, display_order),
    UNIQUE (session_id, lemma_or_form)
);

CREATE INDEX ON vocab_probe_items (session_id, display_order);

ALTER TABLE vocab_probe_responses
    ADD COLUMN probe_item_id UUID REFERENCES vocab_probe_items(id) ON DELETE CASCADE;

CREATE UNIQUE INDEX vocab_probe_responses_item_once
    ON vocab_probe_responses (probe_item_id)
    WHERE probe_item_id IS NOT NULL;

-- Provenance lets a new posterior revise probe-created estimates in either
-- direction without changing words the learner explicitly saved from text.
CREATE TABLE user_word_sources (
    user_word_id     UUID NOT NULL REFERENCES user_words(id) ON DELETE CASCADE,
    source           TEXT NOT NULL CHECK (source IN ('probe')),
    probe_session_id UUID REFERENCES vocab_probe_sessions(id) ON DELETE SET NULL,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_word_id, source)
);

CREATE INDEX ON user_word_sources (source, user_word_id);

-- Safely identify legacy probe-only rows: the old probe wrote probe-v1
-- mastery without a word_context, whereas an explicit SaveWord always writes
-- a context. Rows with ambiguous/manual provenance are left alone.
INSERT INTO user_word_sources (user_word_id, source)
SELECT uw.id, 'probe'
FROM user_words uw
JOIN word_mastery wm
  ON wm.user_word_id = uw.id
 AND wm.skill = 'meaning_recognition'
 AND wm.target_form = ''
 AND wm.model_version = 'probe-v1'
WHERE NOT EXISTS (
    SELECT 1 FROM word_contexts wc WHERE wc.user_word_id = uw.id
)
ON CONFLICT DO NOTHING;

-- +goose Down
DROP TABLE IF EXISTS user_word_sources;
DROP INDEX IF EXISTS vocab_probe_responses_item_once;
ALTER TABLE vocab_probe_responses DROP COLUMN IF EXISTS probe_item_id;
DROP TABLE IF EXISTS vocab_probe_items;
ALTER TABLE vocab_probe_sessions DROP COLUMN IF EXISTS completed_at;
