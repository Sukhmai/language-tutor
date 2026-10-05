-- Consolidated pre-production changes from the unpublished migrations.
-- Production has applied only 00001. Apply this migration with the new
-- application release; the old application uses uniqueness keys removed here.
-- +goose Up

-- From 00003_language_pairs_expand.sql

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

-- Install pair-scoped uniqueness before removing the source-only keys below.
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

-- From 00004_welcome_pair_expand.sql

-- Expand welcome provisioning to carry the directional course key before
-- replacing the user-only primary key below.
ALTER TABLE welcome_provisions ADD COLUMN language TEXT NOT NULL DEFAULT 'es';
ALTER TABLE welcome_provisions ADD COLUMN target_language TEXT NOT NULL DEFAULT 'en';
CREATE UNIQUE INDEX welcome_provisions_pair_identity
    ON welcome_provisions (user_id, language, target_language);

-- From 00005_language_pairs_contract.sql

-- Replace source-only uniqueness so one source lexeme may safely have
-- separate senses/cards for multiple target languages.
ALTER TABLE lexeme_senses DROP CONSTRAINT lexeme_senses_lexeme_id_sense_rank_key;
ALTER TABLE user_words DROP CONSTRAINT user_words_user_id_lexeme_id_key;
ALTER TABLE user_vocab_ability DROP CONSTRAINT user_vocab_ability_pkey;
ALTER TABLE user_lemma_probe_evidence DROP CONSTRAINT user_lemma_probe_evidence_pkey;
DROP INDEX practice_sessions_one_active_per_language;

-- From 00006_welcome_pair_contract.sql

-- The application now claims welcome lessons by course. Remove the legacy
-- user-only key so each user can receive one lesson for each direction.
ALTER TABLE welcome_provisions DROP CONSTRAINT welcome_provisions_pkey;
DROP INDEX welcome_provisions_pair_identity;
ALTER TABLE welcome_provisions ADD CONSTRAINT welcome_provisions_pkey
    PRIMARY KEY (user_id, language, target_language);

-- From 00007_video_practice_expand.sql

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

-- From 00008_video_practice_active_set.sql

CREATE UNIQUE INDEX video_practice_one_active_excerpt
    ON video_practice_sets(user_id,text_id,token_start,token_end)
    WHERE status='active';

-- From 00009_video_practice_more_kinds.sql
-- Adds the recognition and cloze item kinds to video practice sets. Widening
-- the list cannot reject an existing row; NOT VALID + VALIDATE keeps the
-- ALTER from holding a long exclusive lock while existing rows are checked.
-- See docs/video-practice-extend.md.
ALTER TABLE video_practice_items DROP CONSTRAINT video_practice_items_kind_check;
ALTER TABLE video_practice_items ADD CONSTRAINT video_practice_items_kind_check
    CHECK (kind IN ('dictation','shadow','comprehension','meaning','use','recognition','cloze')) NOT VALID;
ALTER TABLE video_practice_items VALIDATE CONSTRAINT video_practice_items_kind_check;

-- From 00010_texts_audio_aligned_at_expand.sql
-- Expand: records when token-to-audio alignment finished (or was given up on),
-- so the reading view can show it as a processing step and refetch timings
-- once it lands. Nullable and without a default, so the ALTER is
-- metadata-only. Rows aligned before this column existed stay NULL until the
-- follow-up backfill migration; until then GetText/ListTexts treat "has token
-- audio timings" as complete.
ALTER TABLE texts ADD COLUMN audio_aligned_at TIMESTAMPTZ;

-- From 00011_video_practice_roster.sql
-- Adaptive video sets: the words a set practises are fixed at Begin (the
-- listen-first screen's staged new words plus a few saved words for review)
-- and each climbs a ladder of item kinds, with items created one at a time.
-- Purely additive: existing sets keep adaptive=false and their static items.
-- See docs/video-practice-adaptive.md.
ALTER TABLE video_practice_sets ADD COLUMN adaptive BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE video_practice_sets ADD COLUMN begun_at TIMESTAMPTZ;

CREATE TABLE video_practice_set_words (
    set_id          UUID NOT NULL REFERENCES video_practice_sets(id) ON DELETE CASCADE,
    user_word_id    UUID NOT NULL REFERENCES user_words(id) ON DELETE CASCADE,
    roster_position INT NOT NULL,
    token_position  INT NOT NULL,
    role            TEXT NOT NULL CHECK (role IN ('new','review')),
    -- Item kinds the word climbs, in order; rung indexes it.
    ladder          TEXT[] NOT NULL,
    start_rung      INT NOT NULL,
    rung            INT NOT NULL,
    misses          INT NOT NULL DEFAULT 0,
    -- Position of the word's latest item, for spacing; NULL before its first.
    last_position   INT,
    last_correct    BOOLEAN,
    status          TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active','learned','unfinished')),
    finished_at     TIMESTAMPTZ,
    PRIMARY KEY (set_id, user_word_id)
);

-- From 00012_welcome_practice_questions.sql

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

-- From 00013_video_excerpts.sql
-- Expand: a video's practice excerpts are planned once, as the last pipeline
-- stage (text:plan_excerpts), instead of being recomputed from the learner's
-- current state on every read. video_excerpts holds that frozen plan and
-- texts.excerpts_planned_at marks it written (an empty plan still sets it).
-- Both are new/nullable, so nothing existing is rewritten; videos that predate
-- the table stay unplanned until db/seed/plan_excerpts is run.
CREATE TABLE video_excerpts (
    text_id       UUID        NOT NULL REFERENCES texts (id) ON DELETE CASCADE,
    token_start   INTEGER     NOT NULL,
    token_end     INTEGER     NOT NULL,
    start_millis  INTEGER,
    end_millis    INTEGER,
    has_audio     BOOLEAN     NOT NULL,
    text          TEXT        NOT NULL,
    translation   TEXT        NOT NULL DEFAULT '',
    score         INTEGER     NOT NULL DEFAULT 0,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (text_id, token_start),
    CHECK (token_end >= token_start)
);

ALTER TABLE texts ADD COLUMN excerpts_planned_at TIMESTAMPTZ;

-- +goose Down

-- Reverse 00013_video_excerpts.sql
ALTER TABLE texts DROP COLUMN excerpts_planned_at;
DROP TABLE video_excerpts;

-- Reverse 00012_welcome_practice_questions.sql
DROP TABLE welcome_practice_questions;

-- Reverse 00011_video_practice_roster.sql
DROP TABLE video_practice_set_words;
ALTER TABLE video_practice_sets DROP COLUMN begun_at;
ALTER TABLE video_practice_sets DROP COLUMN adaptive;

-- Reverse 00010_texts_audio_aligned_at_expand.sql
ALTER TABLE texts DROP COLUMN audio_aligned_at;

-- Reverse 00009_video_practice_more_kinds.sql
-- Left NOT VALID: rows created with the new kinds are kept rather than
-- deleted, and only new writes are held to the narrower list.
ALTER TABLE video_practice_items DROP CONSTRAINT video_practice_items_kind_check;
ALTER TABLE video_practice_items ADD CONSTRAINT video_practice_items_kind_check
    CHECK (kind IN ('dictation','shadow','comprehension','meaning','use')) NOT VALID;

-- Reverse 00008_video_practice_active_set.sql
DROP INDEX video_practice_one_active_excerpt;

-- Reverse 00007_video_practice_expand.sql
DROP TABLE video_practice_attempts;
DROP TABLE video_practice_items;
DROP TABLE video_practice_sets;
DROP TABLE video_word_inspections;

-- Reverse 00006_welcome_pair_contract.sql
-- This rollback can fail after a user has provisions for multiple courses;
-- do not discard those records to force a downgrade.
ALTER TABLE welcome_provisions DROP CONSTRAINT welcome_provisions_pkey;
ALTER TABLE welcome_provisions ADD CONSTRAINT welcome_provisions_pkey PRIMARY KEY (user_id);
CREATE UNIQUE INDEX welcome_provisions_pair_identity
    ON welcome_provisions (user_id, language, target_language);

-- Reverse 00005_language_pairs_contract.sql
-- Reverting after multiple target languages have been used may fail because
-- the old keys collapse distinct course rows. Restore old keys first so a
-- conflict fails visibly instead of discarding learner state.
ALTER TABLE lexeme_senses ADD CONSTRAINT lexeme_senses_lexeme_id_sense_rank_key UNIQUE (lexeme_id, sense_rank);
ALTER TABLE user_words ADD CONSTRAINT user_words_user_id_lexeme_id_key UNIQUE (user_id, lexeme_id);
ALTER TABLE user_vocab_ability ADD CONSTRAINT user_vocab_ability_pkey PRIMARY KEY (user_id, language);
ALTER TABLE user_lemma_probe_evidence ADD CONSTRAINT user_lemma_probe_evidence_pkey PRIMARY KEY (user_id, language, lemma);
CREATE UNIQUE INDEX practice_sessions_one_active_per_language
    ON practice_sessions (user_id, language) WHERE status = 'active';

-- Reverse 00004_welcome_pair_expand.sql
DROP INDEX IF EXISTS welcome_provisions_pair_identity;
ALTER TABLE welcome_provisions DROP COLUMN IF EXISTS target_language;
ALTER TABLE welcome_provisions DROP COLUMN IF EXISTS language;

-- Reverse 00003_language_pairs_expand.sql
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
