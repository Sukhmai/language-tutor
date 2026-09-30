-- Expand: records when token-to-audio alignment finished (or was given up on),
-- so the reading view can show it as a processing step and refetch timings
-- once it lands. Nullable and without a default, so the ALTER is
-- metadata-only. Rows aligned before this column existed stay NULL until the
-- follow-up backfill migration; until then GetText/ListTexts treat "has token
-- audio timings" as complete.

-- +goose Up
ALTER TABLE texts ADD COLUMN audio_aligned_at TIMESTAMPTZ;

-- +goose Down
ALTER TABLE texts DROP COLUMN audio_aligned_at;
