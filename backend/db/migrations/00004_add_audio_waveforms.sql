-- +goose Up
-- 00003 was already applied before waveform support arrived, so this schema
-- addition must remain append-only rather than rewriting the prior migration.
ALTER TABLE text_audio_tracks
  ADD COLUMN IF NOT EXISTS waveform_peaks BYTEA,
  ADD COLUMN IF NOT EXISTS waveform_peak_hz INT;

-- +goose Down
ALTER TABLE text_audio_tracks
  DROP COLUMN waveform_peak_hz,
  DROP COLUMN waveform_peaks;
