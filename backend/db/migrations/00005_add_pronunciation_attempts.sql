-- +goose Up
-- One learner recording scored against a selected phrase. The mic audio itself
-- is never kept here: audio_storage_key points at a transient R2 object that
-- the prosody worker deletes once it has run, after which the column is NULL.
-- provider_raw keeps the scorer's verbatim payload so a composite score can be
-- recomputed, or a provider swapped, without re-collecting audio.
CREATE TABLE pronunciation_attempts (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id            UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    text_id            UUID NOT NULL REFERENCES texts(id) ON DELETE CASCADE,
    token_start        INT  NOT NULL,
    token_end          INT  NOT NULL CHECK (token_end >= token_start),
    reference_text     TEXT NOT NULL,
    language           TEXT NOT NULL,
    provider           TEXT NOT NULL,
    pron_score         DOUBLE PRECISION,
    accuracy_score     DOUBLE PRECISION,
    fluency_score      DOUBLE PRECISION,
    completeness_score DOUBLE PRECISION,
    provider_raw       JSONB NOT NULL,
    prosody_status     TEXT NOT NULL DEFAULT 'pending'
                       CHECK (prosody_status IN ('pending', 'complete', 'unavailable')),
    pace_ratio         DOUBLE PRECISION,
    rhythm_score       DOUBLE PRECISION,
    intonation_score   DOUBLE PRECISION,
    -- Bulky per-attempt prosody arrays (the two resampled pitch contours the
    -- feedback panel overlays) that don't belong in their own scalar columns:
    -- {"native_pitch": [...], "learner_pitch": [...]}. NULL until the prosody
    -- job runs, and stays NULL when the pitch could not be read.
    prosody_detail     JSONB,
    audio_storage_key  TEXT,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX pronunciation_attempts_user_text_idx
    ON pronunciation_attempts (user_id, text_id, created_at DESC);

-- +goose Down
DROP TABLE IF EXISTS pronunciation_attempts;
