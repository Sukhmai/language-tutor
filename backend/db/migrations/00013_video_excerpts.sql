-- Expand: a video's practice excerpts are planned once, as the last pipeline
-- stage (text:plan_excerpts), instead of being recomputed from the learner's
-- current state on every read. video_excerpts holds that frozen plan and
-- texts.excerpts_planned_at marks it written (an empty plan still sets it).
-- Both are new/nullable, so nothing existing is rewritten; videos that predate
-- the table stay unplanned until db/seed/plan_excerpts is run.

-- +goose Up
CREATE TABLE video_excerpts (
    text_id       UUID        NOT NULL REFERENCES texts (id) ON DELETE CASCADE,
    token_start   INTEGER     NOT NULL,
    token_end     INTEGER     NOT NULL,
    start_millis  INTEGER,
    end_millis    INTEGER,
    has_audio     BOOLEAN     NOT NULL,
    text          TEXT        NOT NULL,
    translation   TEXT        NOT NULL DEFAULT '',
    score         INTEGER     NOT NULL DEFAULT 0,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (text_id, token_start),
    CHECK (token_end >= token_start)
);

ALTER TABLE texts ADD COLUMN excerpts_planned_at TIMESTAMPTZ;

-- +goose Down
ALTER TABLE texts DROP COLUMN excerpts_planned_at;
DROP TABLE video_excerpts;
