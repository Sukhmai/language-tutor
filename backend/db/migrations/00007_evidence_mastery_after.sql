-- +goose Up
-- evidence_events records only the raw inputs of a review (outcome, weight,
-- latency); the resulting mastery lived exclusively as mutable current state
-- in word_mastery.mastery_probability and the user_words.mastery_score cache,
-- so a word's mastery history could not be read back at all. This snapshots
-- the composite score as of each event, which is what the word page's
-- mastery-over-time chart and its per-review delta are drawn from.
--
-- Nullable rather than NOT NULL DEFAULT 0: NULL honestly means "written
-- before this column existed", which lets the chart skip the point instead of
-- plotting a fabricated zero. There is deliberately no mastery_delta column --
-- a delta is the difference against the previous event when walking the
-- ordered list, not independent state that could drift from it.
ALTER TABLE evidence_events ADD COLUMN mastery_after DOUBLE PRECISION;

-- +goose Down
ALTER TABLE evidence_events DROP COLUMN mastery_after;
