-- Adaptive video sets: the words a set practises are fixed at Begin (the
-- listen-first screen's staged new words plus a few saved words for review)
-- and each climbs a ladder of item kinds, with items created one at a time.
-- Purely additive: existing sets keep adaptive=false and their static items.
-- See docs/video-practice-adaptive.md.

-- +goose Up
ALTER TABLE video_practice_sets ADD COLUMN adaptive BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE video_practice_sets ADD COLUMN begun_at TIMESTAMPTZ;

CREATE TABLE video_practice_set_words (
    set_id          UUID NOT NULL REFERENCES video_practice_sets(id) ON DELETE CASCADE,
    user_word_id    UUID NOT NULL REFERENCES user_words(id) ON DELETE CASCADE,
    roster_position INT NOT NULL,
    token_position  INT NOT NULL,
    role            TEXT NOT NULL CHECK (role IN ('new','review')),
    -- Item kinds the word climbs, in order; rung indexes it.
    ladder          TEXT[] NOT NULL,
    start_rung      INT NOT NULL,
    rung            INT NOT NULL,
    misses          INT NOT NULL DEFAULT 0,
    -- Position of the word's latest item, for spacing; NULL before its first.
    last_position   INT,
    last_correct    BOOLEAN,
    status          TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active','learned','unfinished')),
    finished_at     TIMESTAMPTZ,
    PRIMARY KEY (set_id, user_word_id)
);

-- +goose Down
DROP TABLE video_practice_set_words;
ALTER TABLE video_practice_sets DROP COLUMN begun_at;
ALTER TABLE video_practice_sets DROP COLUMN adaptive;
