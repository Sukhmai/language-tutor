-- +goose Up
-- Word Storm: a timed lemma-translation game (frontend /practice/storm). A row
-- is created when a run starts, holding the server-picked word list so the
-- finish call can be checked against it; finished_at/score are set when the
-- clock runs out. Runs the learner exits early are never finished and are
-- ignored by highscores. The run row is the game's own record; each answer
-- is also recorded as low-weight learner evidence (evidence_events,
-- source='storm') by FinishStorm via learner.Record.
CREATE TABLE storm_runs (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id         UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    language        TEXT NOT NULL,
    target_language TEXT NOT NULL,
    words           JSONB NOT NULL,
    score           INT CHECK (score >= 0),
    best_streak     INT CHECK (best_streak >= 0),
    answered        INT CHECK (answered >= 0),
    results         JSONB,
    started_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at     TIMESTAMPTZ
);
CREATE INDEX storm_runs_user_finished_idx
    ON storm_runs (user_id, language, finished_at)
    WHERE finished_at IS NOT NULL;

-- +goose Down
DROP TABLE IF EXISTS storm_runs;
