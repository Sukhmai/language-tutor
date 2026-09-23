-- +goose Up
CREATE TABLE trivia_question_inventory (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(), user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    language TEXT NOT NULL, target_lexeme_id UUID NOT NULL REFERENCES lexemes(id) ON DELETE CASCADE,
    target_band TEXT NOT NULL CHECK (target_band IN ('warmup','frontier','stretch')), frequency_rank INT,
    payload JSONB NOT NULL, model_version TEXT NOT NULL, prompt_version TEXT NOT NULL,
    critic_version TEXT NOT NULL, content_hash TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'ready' CHECK (status IN ('ready','used')),
    generated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(), used_at TIMESTAMPTZ,
    CHECK ((status='ready' AND used_at IS NULL) OR status='used'), UNIQUE (user_id,language,content_hash)
);
CREATE INDEX trivia_inventory_ready ON trivia_question_inventory(user_id,language,target_band,generated_at) WHERE status='ready';

CREATE TABLE trivia_generation_batches (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(), user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    language TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','running','completed','failed')),
    requested_count INT NOT NULL CHECK (requested_count BETWEEN 1 AND 40), accepted_count INT NOT NULL DEFAULT 0 CHECK (accepted_count>=0),
    rejected_count INT NOT NULL DEFAULT 0 CHECK (rejected_count>=0), failure_code TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(), started_at TIMESTAMPTZ, completed_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX trivia_generation_one_active ON trivia_generation_batches(user_id,language) WHERE status IN ('pending','running');

CREATE TABLE trivia_runs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(), user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    language TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active','completed','abandoned')),
    strikes SMALLINT NOT NULL DEFAULT 0 CHECK (strikes BETWEEN 0 AND 3), solved_count INT NOT NULL DEFAULT 0 CHECK (solved_count>=0),
    current_streak INT NOT NULL DEFAULT 0 CHECK (current_streak>=0), longest_streak INT NOT NULL DEFAULT 0 CHECK (longest_streak>=0),
    difficulty_level INT NOT NULL DEFAULT 0 CHECK (difficulty_level>=0), created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    completed_at TIMESTAMPTZ, abandoned_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX trivia_runs_one_active ON trivia_runs(user_id,language) WHERE status='active';
CREATE INDEX trivia_runs_personal_best ON trivia_runs(user_id,language,solved_count DESC) WHERE status='completed';

CREATE TABLE trivia_run_items (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(), run_id UUID NOT NULL REFERENCES trivia_runs(id) ON DELETE CASCADE,
    position INT NOT NULL CHECK (position>=0), inventory_id UUID REFERENCES trivia_question_inventory(id) ON DELETE SET NULL,
    fallback_id TEXT, source TEXT NOT NULL CHECK (source IN ('personalized','fallback')),
    target_lexeme_id UUID NOT NULL REFERENCES lexemes(id) ON DELETE RESTRICT,
    target_band TEXT NOT NULL CHECK (target_band IN ('warmup','frontier','stretch')),
    difficulty_level INT NOT NULL CHECK (difficulty_level>=0), question_payload JSONB NOT NULL,
    presented_at TIMESTAMPTZ NOT NULL DEFAULT NOW(), presentation_offset INT NOT NULL DEFAULT 0 CHECK (presentation_offset>=0),
    submitted_answer TEXT, response_kind TEXT CHECK (response_kind IN ('answer','timeout','no_buzz')),
    sentence_index SMALLINT CHECK (sentence_index BETWEEN 1 AND 4), revealed_word_offset INT CHECK (revealed_word_offset>=0),
    response_ms INT CHECK (response_ms>=0), result TEXT CHECK (result IN ('correct','incorrect','timeout','no_buzz')),
    match_type TEXT CHECK (match_type IN ('exact','variant','fuzzy','none')), answered_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(), UNIQUE(run_id,position),
    CHECK ((source='personalized' AND inventory_id IS NOT NULL AND fallback_id IS NULL) OR
           (source='fallback' AND fallback_id IS NOT NULL AND inventory_id IS NULL))
);
CREATE INDEX trivia_run_items_history ON trivia_run_items(target_lexeme_id,presented_at DESC);

-- +goose StatementBegin
CREATE FUNCTION protect_trivia_question_snapshot() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF (NEW.inventory_id,NEW.fallback_id,NEW.source,NEW.target_lexeme_id,NEW.target_band,NEW.difficulty_level,NEW.question_payload,NEW.presented_at)
       IS DISTINCT FROM
       (OLD.inventory_id,OLD.fallback_id,OLD.source,OLD.target_lexeme_id,OLD.target_band,OLD.difficulty_level,OLD.question_payload,OLD.presented_at) THEN
        RAISE EXCEPTION 'trivia question snapshots are immutable';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER trivia_question_snapshot_immutable BEFORE UPDATE ON trivia_run_items
FOR EACH ROW EXECUTE FUNCTION protect_trivia_question_snapshot();

-- +goose Down
DROP FUNCTION IF EXISTS protect_trivia_question_snapshot() CASCADE;
DROP TABLE IF EXISTS trivia_run_items;
DROP TABLE IF EXISTS trivia_runs;
DROP TABLE IF EXISTS trivia_generation_batches;
DROP TABLE IF EXISTS trivia_question_inventory;
