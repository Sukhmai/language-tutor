-- Adds the recognition and cloze item kinds to video practice sets. Widening
-- the list cannot reject an existing row; NOT VALID + VALIDATE keeps the
-- ALTER from holding a long exclusive lock while existing rows are checked.
-- See docs/video-practice-extend.md.

-- +goose Up
ALTER TABLE video_practice_items DROP CONSTRAINT video_practice_items_kind_check;
ALTER TABLE video_practice_items ADD CONSTRAINT video_practice_items_kind_check
    CHECK (kind IN ('dictation','shadow','comprehension','meaning','use','recognition','cloze')) NOT VALID;
ALTER TABLE video_practice_items VALIDATE CONSTRAINT video_practice_items_kind_check;

-- +goose Down
-- Left NOT VALID: rows created with the new kinds are kept rather than
-- deleted, and only new writes are held to the narrower list.
ALTER TABLE video_practice_items DROP CONSTRAINT video_practice_items_kind_check;
ALTER TABLE video_practice_items ADD CONSTRAINT video_practice_items_kind_check
    CHECK (kind IN ('dictation','shadow','comprehension','meaning','use')) NOT VALID;
