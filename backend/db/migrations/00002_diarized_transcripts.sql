-- +goose Up
-- Preserve the display text in texts.content for the existing analyzer while
-- retaining source metadata and timestamped speaker turns for playback/UI.
ALTER TABLE texts
    ADD COLUMN transcript_source TEXT,
    ADD COLUMN transcript_provider TEXT,
    ADD COLUMN transcript_model TEXT;

CREATE TABLE text_transcript_turns (
    text_id UUID NOT NULL REFERENCES texts(id) ON DELETE CASCADE,
    position INT NOT NULL,
    speaker INT NOT NULL CHECK (speaker > 0),
    start_millis INT NOT NULL CHECK (start_millis >= 0),
    end_millis INT NOT NULL CHECK (end_millis >= start_millis),
    confidence DOUBLE PRECISION NOT NULL,
    content TEXT NOT NULL,
    PRIMARY KEY (text_id, position)
);

-- +goose Down
DROP TABLE IF EXISTS text_transcript_turns;
ALTER TABLE texts
    DROP COLUMN IF EXISTS transcript_model,
    DROP COLUMN IF EXISTS transcript_provider,
    DROP COLUMN IF EXISTS transcript_source;
