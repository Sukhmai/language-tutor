-- +goose Up
-- Question content is shared by learners of the same immutable welcome lesson.
-- Practice attempts and progress remain in each learner's own set.
CREATE TABLE welcome_practice_questions (
    lesson_id UUID NOT NULL REFERENCES welcome_lessons(id) ON DELETE CASCADE,
    token_start INT NOT NULL,
    token_end INT NOT NULL CHECK (token_end >= token_start),
    questions JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (lesson_id, token_start, token_end)
);

-- +goose Down
DROP TABLE welcome_practice_questions;
