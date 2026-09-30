-- +goose Up
-- Expand: these tables coexist with legacy scheduled sessions. The legacy
-- tables remain readable until completed recaps have a separate home.
CREATE TABLE video_word_inspections (
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    text_id UUID NOT NULL REFERENCES texts(id) ON DELETE CASCADE,
    token_position INT NOT NULL CHECK (token_position >= 0),
    inspected_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, text_id, token_position)
);

CREATE TABLE video_practice_sets (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    text_id UUID NOT NULL REFERENCES texts(id) ON DELETE CASCADE,
    language TEXT NOT NULL,
    target_language TEXT NOT NULL,
    token_start INT NOT NULL,
    token_end INT NOT NULL CHECK (token_end >= token_start),
    start_millis INT,
    end_millis INT,
    excerpt TEXT NOT NULL,
    translation TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active','completed','abandoned')),
    generation_status TEXT NOT NULL DEFAULT 'pending' CHECK (generation_status IN ('pending','ready','failed')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    completed_at TIMESTAMPTZ
);
CREATE INDEX video_practice_sets_user_text ON video_practice_sets(user_id,text_id,created_at DESC);

CREATE TABLE video_practice_items (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    set_id UUID NOT NULL REFERENCES video_practice_sets(id) ON DELETE CASCADE,
    position INT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('dictation','shadow','comprehension','meaning','use')),
    prompt JSONB NOT NULL,
    answer JSONB NOT NULL DEFAULT '{}',
    user_word_id UUID REFERENCES user_words(id) ON DELETE SET NULL,
    token_start INT,
    token_end INT,
    status TEXT NOT NULL DEFAULT 'ready' CHECK (status IN ('ready','pending','omitted')),
    completed_at TIMESTAMPTZ,
    UNIQUE(set_id,position)
);

CREATE TABLE video_practice_attempts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    item_id UUID NOT NULL REFERENCES video_practice_items(id) ON DELETE CASCADE,
    submission_id UUID NOT NULL,
    response JSONB NOT NULL,
    correct BOOLEAN,
    feedback TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'graded' CHECK (status IN ('graded','pending','failed')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE(item_id,submission_id)
);

-- +goose Down
DROP TABLE video_practice_attempts;
DROP TABLE video_practice_items;
DROP TABLE video_practice_sets;
DROP TABLE video_word_inspections;
