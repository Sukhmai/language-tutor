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
    session_id    UUID             NOT NULL,
    created_at    TIMESTAMPTZ      NOT NULL DEFAULT NOW()
);

CREATE INDEX ON vocab_probe_responses (user_id, language, created_at);

-- A user's saved vocabulary. Keyed directly on (user_id, language, lemma)
-- rather than through a separate `words` table -- frequency data already
-- lives in lemma_frequencies, so a words table would only duplicate it.
-- next_review_at/stability/difficulty/reps/lapses/fsrs_state/scheduled_days/
-- last_reviewed_at together mirror go-fsrs's Card struct, so a row can be
-- round-tripped through the library without a separate cards table.
-- mastery_score is *not* raw FSRS retrievability (which resets to ~1 right
-- after every successful review, regardless of progress) -- it's stability
-- normalized against a target, so it grows monotonically with real
-- progress and doubles as the new<->learning<->known status trigger. See
-- internal/review.
CREATE TABLE user_words (
    id               UUID             PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id          UUID             NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    language         TEXT             NOT NULL,
    lemma            TEXT             NOT NULL,
    status           TEXT             NOT NULL DEFAULT 'new', -- 'new' | 'learning' | 'known'
    created_at       TIMESTAMPTZ      NOT NULL DEFAULT NOW(),
    next_review_at   TIMESTAMPTZ,
    stability        DOUBLE PRECISION,
    difficulty       DOUBLE PRECISION,
    mastery_score    DOUBLE PRECISION NOT NULL DEFAULT 0,
    fsrs_state       SMALLINT         NOT NULL DEFAULT 0, -- go-fsrs State: New=0
    reps             INT              NOT NULL DEFAULT 0,
    lapses           INT              NOT NULL DEFAULT 0,
    scheduled_days   INT              NOT NULL DEFAULT 0,
    last_reviewed_at TIMESTAMPTZ,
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

-- Append-only evidence log for word reviews; the source of truth mastery
-- scores and scheduling will eventually be recomputed from. Nothing writes
-- to or reads from this table yet -- it exists so the schema is ready
-- before any feature depends on it.
CREATE TABLE review_events (
    id            UUID             PRIMARY KEY DEFAULT gen_random_uuid(),
    user_word_id  UUID             NOT NULL REFERENCES user_words(id) ON DELETE CASCADE,
    recall_type   TEXT             NOT NULL, -- 'recognition' for now
    outcome       DOUBLE PRECISION NOT NULL, -- 0-1
    latency_ms    INT,
    metadata      JSONB            NOT NULL DEFAULT '{}',
    created_at    TIMESTAMPTZ      NOT NULL DEFAULT NOW()
);

CREATE INDEX ON review_events (user_word_id, created_at);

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

-- +goose Down
ALTER TABLE texts DROP COLUMN url;
DROP TABLE chat_messages;
DROP TYPE chat_message_role;
ALTER TABLE texts DROP COLUMN source;
DROP TABLE review_events;
DROP TABLE word_contexts;
DROP TABLE user_words;
DROP TABLE vocab_probe_responses;
DROP TABLE user_vocab_ability;
DROP TABLE lemma_pseudowords;
DROP TABLE lemma_senses;
DROP TABLE lemma_frequencies;
DROP TABLE text_tokens;
DROP TABLE texts;
DROP TABLE threads;
DROP TABLE credentials;
DROP TYPE credential_type;
DROP TABLE users;
