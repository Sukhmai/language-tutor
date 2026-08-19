-- +goose Up
CREATE EXTENSION IF NOT EXISTS vector;

CREATE TABLE users (
    id         UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Provider identity lives here, not on users, so adding a new provider
-- (e.g. Apple) never requires a schema change to users itself.
CREATE TYPE credential_type AS ENUM ('google');

CREATE TABLE credentials (
    id              UUID            PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id         UUID            NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    type            credential_type NOT NULL,
    credential_data JSONB           NOT NULL,
    created_at      TIMESTAMPTZ     NOT NULL DEFAULT NOW()
);

CREATE INDEX ON credentials (user_id);
CREATE UNIQUE INDEX ON credentials (type, (credential_data->>'sub'));

-- The unifying entity behind every sidebar item: a topic/conversation the
-- user can resume, fork, or generate more content from. `kind` says what it
-- wraps ('text' for a single pasted/generated text, 'chat' for an ongoing
-- conversation; future kinds like 'quiz'/'video' slot in without a schema
-- change). parent_thread_id supports forking and "generated from" links.
CREATE TABLE threads (
    id               UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id          UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind             TEXT        NOT NULL, -- 'text' | 'chat'
    parent_thread_id UUID        REFERENCES threads(id) ON DELETE SET NULL,
    title            TEXT, -- nullable; sidebar falls back to a content preview
    language         TEXT        NOT NULL DEFAULT 'es',
    target_language  TEXT        NOT NULL DEFAULT 'en',
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_activity_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX ON threads (user_id, last_activity_at, id);
CREATE INDEX ON threads (parent_thread_id);

CREATE TABLE texts (
    id              UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id         UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    thread_id       UUID        NOT NULL REFERENCES threads(id) ON DELETE CASCADE,
    content         TEXT        NOT NULL,
    language        TEXT        NOT NULL DEFAULT 'es',
    target_language TEXT        NOT NULL DEFAULT 'en',
    analyzed_at     TIMESTAMPTZ,
    translated_at   TIMESTAMPTZ,
    transcript_downloaded_at TIMESTAMPTZ,
    transcript_formatted_at   TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX ON texts (user_id, created_at, id);
CREATE INDEX ON texts (thread_id);

-- One row per analyzed token. Populated once by the worker when analysis
-- completes; texts.analyzed_at is set in the same transaction as the last
-- insert here so "analyzed" is atomic from the API's point of view.
CREATE TABLE text_tokens (
    id           UUID             PRIMARY KEY DEFAULT gen_random_uuid(),
    text_id      UUID             NOT NULL REFERENCES texts(id) ON DELETE CASCADE,
    position     INT              NOT NULL,
    surface      TEXT             NOT NULL,
    lemma        TEXT             NOT NULL,
    pos          TEXT             NOT NULL,
    tense        TEXT             NOT NULL DEFAULT '',
    mood         TEXT             NOT NULL DEFAULT '',
    person       TEXT             NOT NULL DEFAULT '',
    number       TEXT             NOT NULL DEFAULT '',
    frequency    DOUBLE PRECISION NOT NULL DEFAULT 0,
    frequency_rank INT            NOT NULL DEFAULT 0,
    translation      TEXT             NOT NULL DEFAULT '',
    alt_translations TEXT[]           NOT NULL DEFAULT '{}',
    start_offset INT              NOT NULL,
    end_offset   INT              NOT NULL
);

CREATE INDEX ON text_tokens (text_id, position);
-- Backs the save-time backfill: finding every other occurrence of a lemma
-- across a user's already-analyzed texts (see word_contexts above).
CREATE INDEX ON text_tokens (LOWER(lemma));

-- Lemma-level frequency dictionary, seeded offline from a preprocessing
-- script (see analyzer/scripts/build_frequency_dict.py). One row per
-- (language, lemma); looked up in batch by the worker after each
-- analyzer call.
-- embedding is seeded separately/offline too (see db/seed/embed_frequencies.go)
-- once lemma_frequencies itself is loaded -- nullable since it's a later
-- enrichment pass, not part of the base frequency data.
CREATE TABLE lemma_frequencies (
    language    TEXT             NOT NULL,
    lemma       TEXT             NOT NULL,
    frequency   DOUBLE PRECISION NOT NULL,
    rank        INT              NOT NULL,
    embedding   VECTOR(384),
    PRIMARY KEY (language, lemma)
);

-- Translations, seeded offline from a preprocessing script (see
-- analyzer/scripts/build_sense_dict.py, which pulls multi-sense data from
-- Wiktionary/kaikki.org) rather than the LLM: a bare lemma has no sentence
-- context to disambiguate, so a static dictionary lookup is cheaper and
-- more deterministic than a per-lemma LLM call. This is the *only* place
-- translations live (lemma_frequencies deliberately does not also carry a
-- translation column -- one source of truth). Keyed by (language, lemma,
-- pos) rather than just (language, lemma) since the correct sense can
-- depend on part of speech (e.g. "llama" the noun vs. a verb form of
-- "llamar"); sense_rank=1 is the primary/most-frequent sense, used both as
-- the instant default translation and, when a lemma has no other rows in
-- that pos, as the answer used directly (no LLM needed). A pos with more
-- than one row is genuinely ambiguous -- the worker (internal/text)
-- resolves those from sentence context via an LLM call instead of trusting
-- sense_rank=1 blindly. Lemmas the dictionary doesn't cover simply have no
-- rows here.
CREATE TABLE lemma_senses (
    language    TEXT NOT NULL,
    lemma       TEXT NOT NULL,
    pos         TEXT NOT NULL,
    sense_rank  INT  NOT NULL,
    translation TEXT NOT NULL,
    PRIMARY KEY (language, lemma, pos, sense_rank)
);

CREATE INDEX ON lemma_senses (language, lemma, pos);

-- Generated non-words used as the "catch" items in the Yes/No vocabulary
-- probe (see internal/vocab/probe.go): a user claiming to know a
-- pseudoword is a direct, per-item signal of overclaiming (guessing,
-- cognate-driven false positives, etc.) that the ability fit corrects
-- for, without needing explicit cognate detection. Seeded offline (see
-- analyzer/scripts/build_pseudoword_dict.py) from an n-gram model trained
-- per frequency band, so each pseudoword's letter patterns/length match
-- real words at that band -- an obviously-fake string wouldn't test
-- overclaiming at all. difficulty is on the same log(rank) scale used for
-- real lemmas (see internal/vocab/irt), so real words and pseudowords can
-- be sampled/fit on one shared difficulty axis.
CREATE TABLE lemma_pseudowords (
    language   TEXT             NOT NULL,
    form       TEXT             NOT NULL,
    difficulty DOUBLE PRECISION NOT NULL,
    PRIMARY KEY (language, form)
);

-- Persisted ability estimate from the Yes/No vocab probe (see
-- internal/vocab/irt): theta/theta_se are a 1-parameter-logistic (Rasch)
-- fit on the log(rank) difficulty scale, refit and overwritten after each
-- probe session rather than versioned, since vocab_probe_responses below
-- retains full history for re-fitting if the model ever changes.
CREATE TABLE user_vocab_ability (
    user_id           UUID             NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    language          TEXT             NOT NULL,
    theta             DOUBLE PRECISION NOT NULL,
    theta_se          DOUBLE PRECISION NOT NULL,
    false_alarm_rate  DOUBLE PRECISION NOT NULL DEFAULT 0,
    updated_at        TIMESTAMPTZ      NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, language)
);

-- One persisted result per completed probe. Keeping the fitted assessment
-- separate from the latest user_vocab_ability snapshot lets provisional word
-- confidence be recomputed without pretending inferred words were reviewed.
CREATE TABLE vocab_probe_sessions (
    id                UUID             PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id           UUID             NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    language          TEXT             NOT NULL,
    theta             DOUBLE PRECISION,
    theta_se          DOUBLE PRECISION,
    false_alarm_rate  DOUBLE PRECISION,
    model_version     TEXT             NOT NULL DEFAULT 'rasch-v1',
    created_at        TIMESTAMPTZ      NOT NULL DEFAULT NOW()
);

CREATE INDEX ON vocab_probe_sessions (user_id, language, created_at);

-- Append-only raw response log from every vocab probe session, one row
-- per item shown. difficulty is snapshotted at ask-time rather than
-- re-joined from lemma_frequencies/lemma_pseudowords at fit time -- same
-- rationale as word_contexts snapshotting pos/translation -- so a past
-- theta fit stays reproducible even if the frequency/pseudoword data is
-- later rebuilt. session_id groups the items of one batch together.
CREATE TABLE vocab_probe_responses (
    id            UUID             PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       UUID             NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    language      TEXT             NOT NULL,
    item_type     TEXT             NOT NULL, -- 'word' | 'pseudoword'
    lemma_or_form TEXT             NOT NULL,
    difficulty    DOUBLE PRECISION NOT NULL,
    known         BOOLEAN          NOT NULL,
    session_id    UUID             NOT NULL REFERENCES vocab_probe_sessions(id) ON DELETE CASCADE,
    created_at    TIMESTAMPTZ      NOT NULL DEFAULT NOW()
);

CREATE INDEX ON vocab_probe_responses (user_id, language, created_at);

-- A user's saved vocabulary. Keyed directly on (user_id, language, lemma)
-- rather than through a separate `words` table -- frequency data already
-- lives in lemma_frequencies, so a words table would only duplicate it.
-- mastery_score is a cached overall knowledge estimate maintained from
-- word_mastery, not a value derived from the review scheduler. next_review_at
-- and next_review_mode are small read-model caches for the dashboard; the
-- source-of-truth schedule lives in review_cards below.
CREATE TABLE user_words (
    id               UUID             PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id          UUID             NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    language         TEXT             NOT NULL,
    lemma            TEXT             NOT NULL,
    status           TEXT             NOT NULL DEFAULT 'new', -- 'new' | 'learning' | 'familiar' | 'strong' | 'known'
    created_at       TIMESTAMPTZ      NOT NULL DEFAULT NOW(),
    next_review_at   TIMESTAMPTZ,
    mastery_score    DOUBLE PRECISION NOT NULL DEFAULT 0,
    -- Recognition is the gentler first exposure; later reviews persist the
    -- selected mode as a dashboard read-model cache. The card owns the
    -- authoritative value.
    next_review_mode  TEXT             NOT NULL DEFAULT 'recognition'
                                      CHECK (next_review_mode IN ('recognition', 'typed_recognition', 'recall')),
    -- Embedding of the lemma (+ an example sentence, when one exists) used
    -- to retrieve topically-relevant target words for chat instead of just
    -- the most recently saved ones. Nullable/backfilled async by a
    -- vocab:embed job on save (see internal/vocab) -- never blocks saving
    -- a word.
    embedding        VECTOR(384)
);

CREATE UNIQUE INDEX ON user_words (user_id, language, lemma);
-- Back the vocab dashboard's weakest/strongest-first and next-review-first
-- word list sorts (see internal/api/vocab.go's ListUserWordsByMasteryAsc/
-- Desc/ByNextReview) -- both are keyset-paginated on (sort column, id).
CREATE INDEX ON user_words (user_id, language, mastery_score, id);
CREATE INDEX ON user_words (user_id, language, next_review_at, id);

-- Per-word knowledge state. The probe contributes a provisional prior; direct
-- evidence contributes weighted positive/negative observations. The cached
-- mastery_probability is recomputed by the mastery domain code and is never
-- derived from FSRS stability.
CREATE TABLE word_mastery (
    user_word_id              UUID             NOT NULL REFERENCES user_words(id) ON DELETE CASCADE,
    skill                     TEXT             NOT NULL, -- e.g. meaning_recognition | cued_recall | production
    target_form               TEXT             NOT NULL DEFAULT '',
    provisional_probability   DOUBLE PRECISION NOT NULL DEFAULT 0 CHECK (provisional_probability BETWEEN 0 AND 1),
    provisional_strength      DOUBLE PRECISION NOT NULL DEFAULT 0 CHECK (provisional_strength >= 0),
    verified_positive_weight  DOUBLE PRECISION NOT NULL DEFAULT 0 CHECK (verified_positive_weight >= 0),
    verified_negative_weight  DOUBLE PRECISION NOT NULL DEFAULT 0 CHECK (verified_negative_weight >= 0),
    mastery_probability       DOUBLE PRECISION NOT NULL DEFAULT 0 CHECK (mastery_probability BETWEEN 0 AND 1),
    verification_count       INT              NOT NULL DEFAULT 0 CHECK (verification_count >= 0),
    last_evidence_at          TIMESTAMPTZ,
    model_version             TEXT             NOT NULL DEFAULT 'beta-v1',
    updated_at                TIMESTAMPTZ      NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_word_id, skill, target_form)
);

CREATE INDEX ON word_mastery (user_word_id, skill);

-- FSRS scheduling state. A card can be inferred from an assessment before it
-- has any real review history; phase distinguishes that from an active FSRS
-- card. target_form is a stable form key for future production/conjugation
-- cards; the initial implementation uses the empty lemma-level key.
CREATE TABLE review_cards (
    id                UUID             PRIMARY KEY DEFAULT gen_random_uuid(),
    user_word_id      UUID             NOT NULL REFERENCES user_words(id) ON DELETE CASCADE,
    skill             TEXT             NOT NULL DEFAULT 'lemma_recall',
    target_form       TEXT             NOT NULL DEFAULT '',
    phase             TEXT             NOT NULL DEFAULT 'new' CHECK (phase IN ('new', 'inferred', 'active')),
    next_review_at    TIMESTAMPTZ,
    stability         DOUBLE PRECISION NOT NULL DEFAULT 0,
    difficulty        DOUBLE PRECISION NOT NULL DEFAULT 0,
    fsrs_state        SMALLINT         NOT NULL DEFAULT 0,
    reps              INT              NOT NULL DEFAULT 0,
    lapses            INT              NOT NULL DEFAULT 0,
    scheduled_days    INT              NOT NULL DEFAULT 0,
    last_reviewed_at  TIMESTAMPTZ,
    next_review_mode  TEXT             NOT NULL DEFAULT 'recognition'
                                      CHECK (next_review_mode IN ('recognition', 'typed_recognition', 'recall')),
    created_at        TIMESTAMPTZ      NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ      NOT NULL DEFAULT NOW(),
    UNIQUE (user_word_id, skill, target_form)
);

CREATE INDEX ON review_cards (user_word_id);
CREATE INDEX ON review_cards (next_review_at, id);

-- Append-only evidence log. This is intentionally broader than a scheduled
-- review: probes, recognition, recall, production, and passive encounters can
-- all produce evidence with different skills and weights.
CREATE TABLE evidence_events (
    id              UUID             PRIMARY KEY DEFAULT gen_random_uuid(),
    user_word_id    UUID             NOT NULL REFERENCES user_words(id) ON DELETE CASCADE,
    review_card_id  UUID             REFERENCES review_cards(id) ON DELETE SET NULL,
    skill           TEXT             NOT NULL,
    source          TEXT             NOT NULL, -- probe | scheduled_review | passive_text | conversation
    target_form     TEXT             NOT NULL DEFAULT '',
    outcome         DOUBLE PRECISION NOT NULL CHECK (outcome BETWEEN 0 AND 1),
    weight          DOUBLE PRECISION NOT NULL DEFAULT 1 CHECK (weight > 0),
    latency_ms      INT,
    source_id       UUID,
    metadata        JSONB            NOT NULL DEFAULT '{}',
    created_at      TIMESTAMPTZ      NOT NULL DEFAULT NOW()
);

CREATE INDEX ON evidence_events (user_word_id, created_at);
CREATE INDEX ON evidence_events (review_card_id, created_at);

-- Where a saved word was encountered. Snapshots offsets/snippet at save
-- time rather than FK'ing to text_tokens, since tokens are deleted and
-- reinserted whenever a text is re-analyzed (see worker.go).
-- start_offset/end_offset are relative to `snippet` itself (not the
-- original text's content) -- that's what the practice-review UI needs to
-- blank the target word out of the sentence it's shown from.
-- pos/translation/alt_translations snapshot the token they were captured
-- from, same rationale as start_offset/end_offset/snippet above -- text_tokens
-- rows are deleted and reinserted on re-analysis, so nothing here is FK'd.
CREATE TABLE word_contexts (
    id               UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_word_id     UUID        NOT NULL REFERENCES user_words(id) ON DELETE CASCADE,
    text_id          UUID        NOT NULL REFERENCES texts(id) ON DELETE CASCADE,
    start_offset     INT         NOT NULL,
    end_offset       INT         NOT NULL,
    token_position   INT         NOT NULL,
    snippet          TEXT        NOT NULL,
    pos              TEXT        NOT NULL DEFAULT '',
    translation      TEXT        NOT NULL DEFAULT '',
    alt_translations TEXT[]      NOT NULL DEFAULT '{}',
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX ON word_contexts (user_word_id);
CREATE INDEX ON word_contexts (text_id);

-- Chat replies are persisted as ordinary texts rows and run through the
-- same analyze/translate pipeline as pasted text; source distinguishes
-- where a text came from for UI/analytics purposes only -- it has no
-- effect on the pipeline itself.
ALTER TABLE texts ADD COLUMN source TEXT NOT NULL DEFAULT 'paste'; -- 'paste' | 'chat' | 'youtube'

CREATE TYPE chat_message_role AS ENUM ('user', 'assistant');

-- User messages are stored for conversational context only -- not
-- analyzed, not linked to a texts row (text_id stays NULL). Assistant
-- messages get text_id populated once the corresponding texts row is
-- created (same request as the insert, see ChatHandler.SendMessage). All
-- messages in a conversation share one threads row (kind='chat'), so a
-- multi-turn chat is a single sidebar item instead of one per turn.
CREATE TABLE chat_messages (
    id         UUID              PRIMARY KEY DEFAULT gen_random_uuid(),
    thread_id  UUID              NOT NULL REFERENCES threads(id) ON DELETE CASCADE,
    role       chat_message_role NOT NULL,
    content    TEXT              NOT NULL,
    text_id    UUID              REFERENCES texts(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ       NOT NULL DEFAULT NOW()
);

CREATE INDEX ON chat_messages (thread_id, created_at);

-- Source URL for texts ingested from an external source (e.g. a YouTube
-- transcript) rather than pasted/generated directly. NULL for
-- source='paste'/'chat'.
ALTER TABLE texts ADD COLUMN url TEXT;

-- Existing YouTube rows already passed through the old combined fetch/
-- formatting handler. Treat rows with content as having completed both
-- transcript stages so the processing checklist does not regress historical
-- texts when this baseline is used to initialize an existing data snapshot.
UPDATE texts
SET transcript_downloaded_at = COALESCE(transcript_downloaded_at, created_at),
    transcript_formatted_at = COALESCE(transcript_formatted_at, created_at)
WHERE source = 'youtube' AND content <> '';

-- +goose Down
ALTER TABLE texts DROP COLUMN IF EXISTS url;
DROP TABLE IF EXISTS chat_messages;
DROP TYPE IF EXISTS chat_message_role;
ALTER TABLE texts DROP COLUMN IF EXISTS source;
-- The IF EXISTS on review_events keeps this development reset compatible
-- with databases created before the evidence_events rename.
DROP TABLE IF EXISTS evidence_events;
DROP TABLE IF EXISTS review_events;
DROP TABLE IF EXISTS review_cards;
DROP TABLE IF EXISTS word_mastery;
DROP TABLE IF EXISTS word_contexts;
DROP TABLE IF EXISTS user_words;
DROP TABLE IF EXISTS vocab_probe_responses;
DROP TABLE IF EXISTS vocab_probe_sessions;
DROP TABLE IF EXISTS user_vocab_ability;
DROP TABLE IF EXISTS lemma_pseudowords;
DROP TABLE IF EXISTS lemma_senses;
DROP TABLE IF EXISTS lemma_frequencies;
DROP TABLE IF EXISTS text_tokens;
DROP TABLE IF EXISTS texts;
DROP TABLE IF EXISTS threads;
DROP TABLE IF EXISTS credentials;
DROP TYPE IF EXISTS credential_type;
DROP TABLE IF EXISTS users;
