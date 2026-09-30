-- +goose Up
CREATE UNIQUE INDEX video_practice_one_active_excerpt
    ON video_practice_sets(user_id,text_id,token_start,token_end)
    WHERE status='active';

-- +goose Down
DROP INDEX video_practice_one_active_excerpt;
