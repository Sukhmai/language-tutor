-- +goose Up
-- Review items keep their serialized prompt when their scheduled card is
-- deleted. Preserve that existing ON DELETE SET NULL behavior while keeping
-- production items strictly tied to one attempt.
ALTER TABLE practice_session_items
    DROP CONSTRAINT practice_session_items_target_check,
    ADD CONSTRAINT practice_session_items_target_check CHECK (
        (item_type = 'review' AND production_attempt_id IS NULL)
        OR
        (item_type = 'production' AND review_card_id IS NULL AND production_attempt_id IS NOT NULL)
    );

-- +goose Down
ALTER TABLE practice_session_items
    DROP CONSTRAINT practice_session_items_target_check,
    ADD CONSTRAINT practice_session_items_target_check CHECK (
        (item_type = 'review' AND review_card_id IS NOT NULL AND production_attempt_id IS NULL)
        OR
        (item_type = 'production' AND review_card_id IS NULL AND production_attempt_id IS NOT NULL)
    );
