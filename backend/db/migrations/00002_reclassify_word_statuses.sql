-- +goose Up
-- Reclassify persisted cache values to the learner-facing mastery tiers. New
-- rows retain their lifecycle state; every other status is derived solely
-- from mastery_score.
UPDATE user_words
SET status = CASE
    WHEN mastery_score >= 0.9 THEN 'known'
    WHEN mastery_score >= 0.75 THEN 'strong'
    WHEN mastery_score >= 0.60 THEN 'familiar'
    ELSE 'learning'
END
WHERE status <> 'new';

-- +goose Down
-- The prior 0.25 cutoff cannot restore an earlier semantic classification
-- after direct evidence has changed a word, so this is intentionally a
-- no-op. Development rollback remains safe for the schema because this
-- migration changes data only.
SELECT 1;
