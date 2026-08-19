-- +goose Up
ALTER TABLE texts
    ADD COLUMN audio_downloaded_at TIMESTAMPTZ,
    ADD COLUMN transcribed_at TIMESTAMPTZ;

-- +goose Down
ALTER TABLE texts
    DROP COLUMN IF EXISTS transcribed_at,
    DROP COLUMN IF EXISTS audio_downloaded_at;
