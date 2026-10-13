-- +goose NO TRANSACTION
-- +goose Up
-- Each deleted text token triggers a foreign-key lookup in this table. The
-- existing (track_id, text_token_id) key cannot serve a lookup by token ID
-- alone, making deletion of thousands of provisioned welcome copies scan the
-- entire timings table once per token. Build online because the table can be
-- large in production and reading/playback must continue during rollout.
CREATE INDEX CONCURRENTLY IF NOT EXISTS text_token_audio_timings_token_id_idx
    ON text_token_audio_timings (text_token_id);

-- +goose Down
DROP INDEX CONCURRENTLY text_token_audio_timings_token_id_idx;
