-- One-off backfill: recompute user_words.status for existing rows under
-- the 5-tier mastery scheme (see internal/review.MasteryTiers/StatusFor).
-- Existing rows still carry status as computed under the old 3-value
-- scheme (new/learning/known, with known requiring mastery_score >= 1)
-- until their next review recomputes it -- this catches them up
-- immediately instead of leaving them stuck under a stale label. Safe to
-- run more than once (idempotent); a no-op once every row's status
-- already matches its mastery_score.
--
-- Thresholds duplicated here must match internal/review.MasteryTiers --
-- this is a run-once script, not a live code path, so that's an
-- acceptable one-time duplication rather than a shared source of truth.
--
-- Run manually after deploying the status-tier change:
--   psql "$DATABASE_URL" -f db/seed/backfill_mastery_status.sql

UPDATE user_words
SET status = CASE
  WHEN reps = 0 THEN 'new'
  WHEN mastery_score >= 0.8 THEN 'known'
  WHEN mastery_score >= 0.5 THEN 'strong'
  WHEN mastery_score >= 0.25 THEN 'familiar'
  ELSE 'learning'
END
WHERE status != CASE
  WHEN reps = 0 THEN 'new'
  WHEN mastery_score >= 0.8 THEN 'known'
  WHEN mastery_score >= 0.5 THEN 'strong'
  WHEN mastery_score >= 0.25 THEN 'familiar'
  ELSE 'learning'
END;
