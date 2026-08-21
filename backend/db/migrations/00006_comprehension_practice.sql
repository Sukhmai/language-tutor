-- +goose Up
-- A comprehension session is an activity within a material thread, not a
-- thread of its own. Keeping the foreign key on the existing thread is what
-- lets one sidebar item collect questions, recordings, and future actions.
CREATE TYPE comprehension_generation_status AS ENUM ('queued', 'generating', 'ready', 'failed');
CREATE TYPE comprehension_attempt_status AS ENUM ('draft', 'grading', 'graded', 'failed');

CREATE TABLE comprehension_sessions (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    thread_id         UUID NOT NULL UNIQUE REFERENCES threads(id) ON DELETE CASCADE,
    source_text_id    UUID NOT NULL REFERENCES texts(id) ON DELETE CASCADE,
    question_count    INT NOT NULL CHECK (question_count BETWEEN 1 AND 10),
    generation_status comprehension_generation_status NOT NULL DEFAULT 'queued',
    failure_message   TEXT,
    model             TEXT NOT NULL DEFAULT '',
    prompt_version    TEXT NOT NULL DEFAULT 'comprehension-v1',
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    generated_at      TIMESTAMPTZ
);

CREATE TABLE comprehension_questions (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id       UUID NOT NULL REFERENCES comprehension_sessions(id) ON DELETE CASCADE,
    position         INT NOT NULL,
    prompt           TEXT NOT NULL,
    reference_answer TEXT NOT NULL,
    rubric           TEXT NOT NULL,
    evidence         TEXT NOT NULL,
    UNIQUE (session_id, position)
);

CREATE TABLE comprehension_attempts (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id       UUID NOT NULL REFERENCES comprehension_sessions(id) ON DELETE CASCADE,
    user_id          UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    status           comprehension_attempt_status NOT NULL DEFAULT 'draft',
    overall_feedback TEXT NOT NULL DEFAULT '',
    failure_message  TEXT,
    model            TEXT NOT NULL DEFAULT '',
    prompt_version   TEXT NOT NULL DEFAULT 'comprehension-grade-v1',
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    submitted_at     TIMESTAMPTZ,
    graded_at        TIMESTAMPTZ
);

CREATE INDEX ON comprehension_attempts (session_id, user_id, created_at DESC);

CREATE TABLE comprehension_answers (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    attempt_id  UUID NOT NULL REFERENCES comprehension_attempts(id) ON DELETE CASCADE,
    question_id UUID NOT NULL REFERENCES comprehension_questions(id) ON DELETE CASCADE,
    answer      TEXT NOT NULL DEFAULT '',
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (attempt_id, question_id)
);

CREATE TABLE comprehension_answer_grades (
    answer_id       UUID PRIMARY KEY REFERENCES comprehension_answers(id) ON DELETE CASCADE,
    score           SMALLINT NOT NULL CHECK (score BETWEEN 0 AND 3),
    feedback        TEXT NOT NULL,
    correction      TEXT NOT NULL,
    evidence        TEXT NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- +goose Down
DROP TABLE IF EXISTS comprehension_answer_grades;
DROP TABLE IF EXISTS comprehension_answers;
DROP TABLE IF EXISTS comprehension_attempts;
DROP TABLE IF EXISTS comprehension_questions;
DROP TABLE IF EXISTS comprehension_sessions;
DROP TYPE IF EXISTS comprehension_attempt_status;
DROP TYPE IF EXISTS comprehension_generation_status;
