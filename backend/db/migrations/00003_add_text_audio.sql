-- +goose Up
-- Audio is durable media, not an implementation detail of transcription.
-- Keep object storage metadata in Postgres; media bytes remain private in R2.
CREATE TABLE audio_assets (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    storage_provider TEXT NOT NULL CHECK (storage_provider IN ('r2')),
    storage_key      TEXT NOT NULL UNIQUE,
    content_type     TEXT NOT NULL,
    byte_size        BIGINT NOT NULL CHECK (byte_size >= 0),
    sha256           TEXT NOT NULL,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE text_audio_tracks (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    text_id        UUID NOT NULL REFERENCES texts(id) ON DELETE CASCADE,
    audio_asset_id UUID NOT NULL REFERENCES audio_assets(id) ON DELETE RESTRICT,
    kind           TEXT NOT NULL CHECK (kind IN ('original')),
    language       TEXT NOT NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (text_id, kind)
);

CREATE INDEX text_audio_tracks_text_id_idx ON text_audio_tracks (text_id);

-- Provider word timings are immutable source evidence. They are deliberately
-- separate from text_tokens because re-analysis replaces those token rows.
CREATE TABLE audio_transcript_words (
    track_id     UUID NOT NULL REFERENCES text_audio_tracks(id) ON DELETE CASCADE,
    position     INT NOT NULL,
    surface      TEXT NOT NULL,
    start_millis INT NOT NULL CHECK (start_millis >= 0),
    end_millis   INT NOT NULL CHECK (end_millis >= start_millis),
    confidence   DOUBLE PRECISION NOT NULL DEFAULT 0,
    speaker      INT NOT NULL DEFAULT 0 CHECK (speaker >= 0),
    PRIMARY KEY (track_id, position)
);

-- These rows are rebuilt after every linguistic analysis and cascade when
-- text_tokens are replaced. They make selections and sentence contexts direct
-- timestamp ranges instead of creating duplicate audio clips.
CREATE TABLE text_token_audio_timings (
    track_id      UUID NOT NULL REFERENCES text_audio_tracks(id) ON DELETE CASCADE,
    text_token_id UUID NOT NULL REFERENCES text_tokens(id) ON DELETE CASCADE,
    start_millis  INT NOT NULL CHECK (start_millis >= 0),
    end_millis    INT NOT NULL CHECK (end_millis >= start_millis),
    confidence    DOUBLE PRECISION NOT NULL DEFAULT 0,
    PRIMARY KEY (track_id, text_token_id)
);

CREATE INDEX text_token_audio_timings_track_token_idx
    ON text_token_audio_timings (track_id, text_token_id);

-- +goose Down
DROP TABLE IF EXISTS text_token_audio_timings;
DROP TABLE IF EXISTS audio_transcript_words;
DROP TABLE IF EXISTS text_audio_tracks;
DROP TABLE IF EXISTS audio_assets;
