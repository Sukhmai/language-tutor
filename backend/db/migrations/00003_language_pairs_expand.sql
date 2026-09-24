-- +goose Up
-- Expand phase: add the target language to course-scoped records while
-- preserving the existing Spanish -> English data and uniqueness constraints.
ALTER TABLE lexeme_senses ADD COLUMN target_language TEXT NOT NULL DEFAULT 'en';
ALTER TABLE user_words ADD COLUMN target_language TEXT NOT NULL DEFAULT 'en';
ALTER TABLE user_vocab_ability ADD COLUMN target_language TEXT NOT NULL DEFAULT 'en';
ALTER TABLE vocab_probe_sessions ADD COLUMN target_language TEXT NOT NULL DEFAULT 'en';
ALTER TABLE vocab_probe_responses ADD COLUMN target_language TEXT NOT NULL DEFAULT 'en';
ALTER TABLE user_lemma_probe_evidence ADD COLUMN target_language TEXT NOT NULL DEFAULT 'en';
ALTER TABLE practice_sessions ADD COLUMN target_language TEXT NOT NULL DEFAULT 'en';
ALTER TABLE production_attempts ADD COLUMN target_language TEXT NOT NULL DEFAULT 'en';

-- New uniqueness is installed before code starts writing pair-scoped data.
-- The old source-only constraints remain through this expand deployment and
-- are removed in 00005 after the pair-aware application has rolled out.
CREATE UNIQUE INDEX lexeme_senses_pair_rank_key
    ON lexeme_senses (lexeme_id, target_language, sense_rank);
CREATE UNIQUE INDEX user_words_pair_identity
    ON user_words (user_id, lexeme_id, target_language);
CREATE UNIQUE INDEX user_vocab_ability_pair_identity
    ON user_vocab_ability (user_id, language, target_language);
CREATE UNIQUE INDEX user_lemma_probe_evidence_pair_identity
    ON user_lemma_probe_evidence (user_id, language, target_language, lemma);
CREATE UNIQUE INDEX practice_sessions_one_active_pair
    ON practice_sessions (user_id, language, target_language)
    WHERE status = 'active';
CREATE INDEX practice_sessions_pair_user_created_at
    ON practice_sessions (user_id, language, target_language, created_at DESC);
CREATE TABLE user_active_course (
    user_id UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    language TEXT NOT NULL DEFAULT 'es',
    target_language TEXT NOT NULL DEFAULT 'en',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO user_active_course (user_id, language, target_language)
SELECT id, 'es', 'en' FROM users
ON CONFLICT (user_id) DO NOTHING;

-- +goose Down
DROP TABLE IF EXISTS user_active_course;
DROP INDEX IF EXISTS practice_sessions_pair_user_created_at;
DROP INDEX IF EXISTS practice_sessions_one_active_pair;
DROP INDEX IF EXISTS user_lemma_probe_evidence_pair_identity;
DROP INDEX IF EXISTS user_vocab_ability_pair_identity;
DROP INDEX IF EXISTS user_words_pair_identity;
DROP INDEX IF EXISTS lexeme_senses_pair_rank_key;
ALTER TABLE production_attempts DROP COLUMN IF EXISTS target_language;
ALTER TABLE practice_sessions DROP COLUMN IF EXISTS target_language;
ALTER TABLE user_lemma_probe_evidence DROP COLUMN IF EXISTS target_language;
ALTER TABLE vocab_probe_responses DROP COLUMN IF EXISTS target_language;
ALTER TABLE vocab_probe_sessions DROP COLUMN IF EXISTS target_language;
ALTER TABLE user_vocab_ability DROP COLUMN IF EXISTS target_language;
ALTER TABLE user_words DROP COLUMN IF EXISTS target_language;
ALTER TABLE lexeme_senses DROP COLUMN IF EXISTS target_language;
