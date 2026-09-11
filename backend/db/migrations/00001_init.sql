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
    -- `source` is intentionally data, not a different text subtype: every
    -- source runs through the same analysis pipeline.
    source          TEXT        NOT NULL DEFAULT 'paste', -- paste | chat | youtube
    url             TEXT,
    transcript_source   TEXT,
    transcript_provider TEXT,
    transcript_model    TEXT,
    audio_downloaded_at TIMESTAMPTZ,
    transcribed_at      TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX ON texts (user_id, created_at, id);
CREATE INDEX ON texts (thread_id);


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

-- The per-POS split of each lemma, seeded offline (see
-- analyzer/scripts/build_lexeme_freq_dict.py) by POS-tagging a ~100M-token
-- sample of OPUS OpenSubtitles with the same spaCy pipeline used at
-- runtime. This is the evidence behind every (lemma, pos) decision in the
-- product: which lexemes a context-free vocab probe may credit, which
-- lexeme is a lemma's primary onboarding target, per-lexeme frequency_rank,
-- and same-POS distractor matching.
--
-- Stores a distribution, never a magnitude. lemma_frequencies' counts come
-- from the *entire* corpus (via hermitdave's es_50k.txt), so the sample
-- here would only degrade them; absolute lexeme frequency is the product
-- lemma_frequencies.frequency * pos_share, and rank below is materialized
-- over that product because it is what callers actually read. pos_share
-- sums to 1 within a (language, lemma).
--
-- AUX is folded into VERB before counting, mirroring the collapse in
-- senseIndex.lookup (internal/text/handlers.go): Wiktionary has no AUX
-- category, so the dictionary only ever holds those lemmas under VERB.
--
-- Coverage is not universal. Lemmas below a sampled-occurrence floor are
-- omitted rather than given a noisy split, and the sample thins out past
-- roughly rank 10000, so callers must fall back to lexemes.is_primary_lemma
-- when a lemma has no rows here.
CREATE TABLE lexeme_frequencies (
    language   TEXT             NOT NULL,
    lemma      TEXT             NOT NULL,
    pos        TEXT             NOT NULL,
    pos_share  DOUBLE PRECISION NOT NULL CHECK (pos_share BETWEEN 0 AND 1),
    rank       INT              NOT NULL,
    PRIMARY KEY (language, lemma, pos),
    FOREIGN KEY (language, lemma) REFERENCES lemma_frequencies (language, lemma)
);

CREATE INDEX ON lexeme_frequencies (language, lemma, pos_share);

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
CREATE TABLE lexemes (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    language          TEXT NOT NULL,
    lemma             TEXT NOT NULL,
    pos               TEXT NOT NULL,
    -- A context-free probe needs one honest onboarding target: the single
    -- lexeme that carries the lemma's verification card, and the only one
    -- seeded at all for lemmas the corpus sample missed. Set offline to
    -- lexeme_frequencies' argmax(pos_share), falling back to dictionary
    -- entry order where there is no split; never inferred from SQL ordering.
    -- Probe seeding credits this lexeme plus every other one clearing a
    -- pos_share floor, so a lemma can credit more than one.
    is_primary_lemma  BOOLEAN NOT NULL DEFAULT FALSE,
    UNIQUE (language, lemma, pos)
);

CREATE UNIQUE INDEX lexemes_one_primary_per_lemma
    ON lexemes (language, lemma) WHERE is_primary_lemma;

CREATE TABLE lexeme_senses (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    lexeme_id   UUID NOT NULL REFERENCES lexemes(id) ON DELETE CASCADE,
    sense_key   TEXT NOT NULL UNIQUE,
    sense_rank  INT  NOT NULL CHECK (sense_rank > 0),
    translation TEXT NOT NULL,
    -- Dictionary-backed and LLM-generated senses share one relation so
    -- text_tokens, word_contexts, and user_words can keep a single FK
    -- target. The lifecycle pair below is what keeps provisional model
    -- output out of canonical-only consumers until it is reviewed or
    -- promoted; a seeded row is ('dictionary', 'canonical') by default.
    source      TEXT NOT NULL DEFAULT 'dictionary'
                CHECK (source IN ('dictionary', 'llm')),
    status      TEXT NOT NULL DEFAULT 'canonical'
                CHECK (status IN ('canonical', 'provisional', 'rejected')),
    UNIQUE (lexeme_id, sense_rank)
);

CREATE INDEX ON lexeme_senses (lexeme_id, sense_rank);
CREATE INDEX lexeme_senses_lexeme_status_rank_idx
    ON lexeme_senses (lexeme_id, status, sense_rank);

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
    -- The dictionary lexeme (lemma + POS) this occurrence belongs to. Written
    -- by HandleAnalyze from the tagger's own lemma/POS, so it is known before
    -- any LLM runs -- which is what lets a token be recognised as saved
    -- vocabulary even when its contextual sense never resolves. Nullable only
    -- when the dictionary has no entry for the tagged (lemma, pos) at all,
    -- e.g. a mis-tagged transcript token.
    lexeme_id    UUID             REFERENCES lexemes(id) ON DELETE SET NULL,
    -- The canonical sense selected for this occurrence. It is nullable when
    -- the contextual resolver cannot safely ground its gloss in the seeded
    -- dictionary; the contextual translation remains useful in that case.
    -- This is per-occurrence meaning, NOT vocabulary identity -- see user_words.
    lexeme_sense_id UUID             REFERENCES lexeme_senses(id) ON DELETE SET NULL,
    start_offset INT              NOT NULL,
    end_offset   INT              NOT NULL
);

CREATE INDEX ON text_tokens (text_id, position);
-- Backs the save-time backfill: finding every other occurrence of a lemma
-- across a user's already-analyzed texts (see word_contexts above).
CREATE INDEX ON text_tokens (LOWER(lemma));
-- Backs the bulk probe-seeded context backfill (FindOtherLexemeOccurrencesBulk):
-- a WHERE lexeme_id = ANY(...) scan across up to thousands of newly-seeded
-- lexemes at once. Partial since lexeme_id is nullable and only resolved
-- tokens are ever useful for this lookup.
CREATE INDEX ON text_tokens (lexeme_id) WHERE lexeme_id IS NOT NULL;

-- Sentence-level translations are stored separately from token annotations so
-- the reader can render aligned source/target sentences without recomputing
-- sentence boundaries on every view.
CREATE TABLE text_sentence_translations (
    id                  UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    text_id             UUID        NOT NULL REFERENCES texts(id) ON DELETE CASCADE,
    position            INTEGER     NOT NULL,
    source_start_offset INTEGER     NOT NULL,
    source_end_offset   INTEGER     NOT NULL,
    token_start         INTEGER     NOT NULL,
    token_end           INTEGER     NOT NULL,
    source_text         TEXT        NOT NULL,
    translation         TEXT        NOT NULL,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (text_id, position),
    CHECK (source_start_offset >= 0),
    CHECK (source_end_offset > source_start_offset),
    CHECK (token_end >= token_start)
);

CREATE INDEX text_sentence_translations_token_range_idx
    ON text_sentence_translations (text_id, token_start, token_end);

-- Audio is durable media, not an implementation detail of transcription.
-- Keep object storage metadata in Postgres; media bytes remain private in R2.
CREATE TABLE audio_assets (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    storage_provider TEXT NOT NULL CHECK (storage_provider IN ('r2')),
    storage_key      TEXT NOT NULL UNIQUE,
    content_type     TEXT NOT NULL,
    byte_size        BIGINT NOT NULL CHECK (byte_size >= 0),
    sha256           TEXT NOT NULL,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE text_audio_tracks (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    text_id          UUID NOT NULL REFERENCES texts(id) ON DELETE CASCADE,
    audio_asset_id   UUID NOT NULL REFERENCES audio_assets(id) ON DELETE RESTRICT,
    kind             TEXT NOT NULL CHECK (kind IN ('original')),
    language         TEXT NOT NULL,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    waveform_peaks   BYTEA,
    waveform_peak_hz INT,
    UNIQUE (text_id, kind)
);

CREATE INDEX text_audio_tracks_text_id_idx ON text_audio_tracks (text_id);

-- Provider word timings are immutable source evidence. They are deliberately
-- separate from text_tokens because re-analysis replaces those token rows.
CREATE TABLE audio_transcript_words (
    track_id     UUID NOT NULL REFERENCES text_audio_tracks(id) ON DELETE CASCADE,
    position     INT NOT NULL,
    surface      TEXT NOT NULL,
    start_millis INT NOT NULL CHECK (start_millis >= 0),
    end_millis   INT NOT NULL CHECK (end_millis >= start_millis),
    confidence   DOUBLE PRECISION NOT NULL DEFAULT 0,
    speaker      INT NOT NULL DEFAULT 0 CHECK (speaker >= 0),
    PRIMARY KEY (track_id, position)
);

-- These rows are rebuilt after every linguistic analysis and cascade when
-- text_tokens are replaced. They make selections and sentence contexts direct
-- timestamp ranges instead of creating duplicate audio clips.
CREATE TABLE text_token_audio_timings (
    track_id      UUID NOT NULL REFERENCES text_audio_tracks(id) ON DELETE CASCADE,
    text_token_id UUID NOT NULL REFERENCES text_tokens(id) ON DELETE CASCADE,
    start_millis  INT NOT NULL CHECK (start_millis >= 0),
    end_millis    INT NOT NULL CHECK (end_millis >= start_millis),
    confidence    DOUBLE PRECISION NOT NULL DEFAULT 0,
    PRIMARY KEY (track_id, text_token_id)
);

CREATE INDEX text_token_audio_timings_track_token_idx
    ON text_token_audio_timings (track_id, text_token_id);

-- One learner recording scored against a selected phrase. The mic audio itself
-- is never kept here: audio_storage_key points at a transient R2 object that
-- the prosody worker deletes once it has run, after which the column is NULL.
CREATE TABLE pronunciation_attempts (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id            UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    text_id            UUID NOT NULL REFERENCES texts(id) ON DELETE CASCADE,
    token_start        INT  NOT NULL,
    token_end          INT  NOT NULL CHECK (token_end >= token_start),
    reference_text     TEXT NOT NULL,
    language           TEXT NOT NULL,
    provider           TEXT NOT NULL,
    pron_score         DOUBLE PRECISION,
    accuracy_score     DOUBLE PRECISION,
    fluency_score      DOUBLE PRECISION,
    completeness_score DOUBLE PRECISION,
    provider_raw       JSONB NOT NULL,
    prosody_status     TEXT NOT NULL DEFAULT 'pending'
                       CHECK (prosody_status IN ('pending', 'complete', 'unavailable')),
    pace_ratio         DOUBLE PRECISION,
    rhythm_score       DOUBLE PRECISION,
    intonation_score   DOUBLE PRECISION,
    prosody_detail     JSONB,
    audio_storage_key  TEXT,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX pronunciation_attempts_user_text_idx
    ON pronunciation_attempts (user_id, text_id, created_at DESC);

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

-- Probe eligibility is narrower than raw frequency data: subtitle noise and
-- proper names can be annotated in a text without becoming assessment items.
CREATE TABLE probe_lexemes (
    language TEXT NOT NULL,
    lemma    TEXT NOT NULL,
    rank     INT  NOT NULL CHECK (rank > 0),
    PRIMARY KEY (language, lemma),
    UNIQUE (language, rank),
    FOREIGN KEY (language, lemma) REFERENCES lemma_frequencies (language, lemma)
);
CREATE INDEX ON probe_lexemes (language, rank);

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
    -- Multi-round adaptive probing (see internal/vocab/probe.go,
    -- SubmitVocabProbe): round 1 samples broadly across the whole rank
    -- range, then the server refits an interim (never-persisted) estimate
    -- from round 1's responses alone and uses it to pick round 2's bands,
    -- concentrating the second half of the item budget where it's actually
    -- informative for this user. batch_size is snapshotted at creation so
    -- a later round's item count can be derived consistently with round 1's.
    round             INT              NOT NULL DEFAULT 1 CHECK (round > 0),
    batch_size        INT              NOT NULL DEFAULT 80 CHECK (batch_size > 0),
    created_at        TIMESTAMPTZ      NOT NULL DEFAULT NOW(),
    completed_at      TIMESTAMPTZ
);

CREATE INDEX ON vocab_probe_sessions (user_id, language, created_at);

CREATE TABLE vocab_probe_items (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id    UUID NOT NULL REFERENCES vocab_probe_sessions(id) ON DELETE CASCADE,
    item_type     TEXT NOT NULL CHECK (item_type IN ('word', 'pseudoword')),
    lemma_or_form TEXT NOT NULL,
    difficulty    DOUBLE PRECISION NOT NULL,
    display_order INT NOT NULL CHECK (display_order >= 0),
    -- Which probing round this item belongs to (see vocab_probe_sessions.round
    -- above) -- lets a session's later round add more items without
    -- colliding with round 1's display_order/lemma_or_form uniqueness.
    round         INT NOT NULL DEFAULT 1 CHECK (round > 0),
    UNIQUE (session_id, display_order),
    UNIQUE (session_id, lemma_or_form)
);

CREATE INDEX ON vocab_probe_items (session_id, display_order);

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
    probe_item_id UUID REFERENCES vocab_probe_items(id) ON DELETE CASCADE,
    created_at    TIMESTAMPTZ      NOT NULL DEFAULT NOW()
);

CREATE INDEX ON vocab_probe_responses (user_id, language, created_at);
CREATE UNIQUE INDEX vocab_probe_responses_item_once
    ON vocab_probe_responses (probe_item_id) WHERE probe_item_id IS NOT NULL;

-- Probe results are lemma-level because the prompt has no occurrence, POS,
-- or sense. They are evidence for later promotion, never a practice target.
CREATE TABLE user_lemma_probe_evidence (
    user_id       UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    language      TEXT NOT NULL,
    lemma         TEXT NOT NULL,
    probability   DOUBLE PRECISION NOT NULL CHECK (probability BETWEEN 0 AND 1),
    strength      DOUBLE PRECISION NOT NULL CHECK (strength >= 0),
    session_id    UUID REFERENCES vocab_probe_sessions(id) ON DELETE SET NULL,
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_id, language, lemma)
);

-- A learner's durable vocabulary unit is a LEXEME (lemma + POS). Homographs
-- stay separate -- "bajo" the preposition and "bajo" the noun are different
-- words to learn -- but alternate meanings within one lexeme are not: nobody
-- learns "hora = hour" and then separately learns "hora = time" as an
-- unrelated item, they learn "hora" and its range widens.
-- Sense is therefore an attribute of an ENCOUNTER, not of the vocabulary
-- item: which sense a given occurrence carried lives in
-- word_contexts.lexeme_sense_id, one row per sighting. Keying identity on
-- sense instead made every alternate meaning of a known word read as an
-- unsaved word, which is both wrong and, to a reader, baffling.
-- There is still no lemma-only row: POS is part of the identity.
CREATE TABLE user_words (
    id                UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id           UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    lexeme_id         UUID NOT NULL REFERENCES lexemes(id) ON DELETE CASCADE,
    -- The sense this word was first met in: provenance and the source of the
    -- display snapshot below, never identity. NULL when the introducing
    -- occurrence's meaning never resolved -- that is a savable word, not an
    -- error.
    lexeme_sense_id   UUID REFERENCES lexeme_senses(id) ON DELETE SET NULL,
    -- Stable display snapshot for the learner target. The canonical meaning
    -- remains lexeme_senses; these fields make a scheduled card reproducible
    -- even if a later dictionary rebuild rephrases a gloss.
    language          TEXT NOT NULL,
    lemma             TEXT NOT NULL,
    pos               TEXT NOT NULL,
    translation       TEXT NOT NULL,
    translation_source TEXT NOT NULL DEFAULT 'language_tutor'
                      CHECK (translation_source IN ('language_tutor', 'anki')),
    status            TEXT NOT NULL DEFAULT 'new',
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    next_review_at    TIMESTAMPTZ,
    mastery_score     DOUBLE PRECISION NOT NULL DEFAULT 0,
    next_review_mode  TEXT NOT NULL DEFAULT 'recognition'
                      CHECK (next_review_mode IN ('recognition', 'typed_recognition', 'recall')),
    embedding         VECTOR(384),
    UNIQUE (user_id, lexeme_id)
);

CREATE INDEX ON user_words (user_id, mastery_score, id);
CREATE INDEX ON user_words (user_id, next_review_at, id);

-- Provenance is distinct from the lemma-level statistical prior: it records
-- which primary sense cards were created to verify that prior.
CREATE TABLE user_word_sources (
    user_word_id      UUID NOT NULL REFERENCES user_words(id) ON DELETE CASCADE,
    source            TEXT NOT NULL CHECK (source IN ('probe', 'anki')),
    probe_session_id  UUID REFERENCES vocab_probe_sessions(id) ON DELETE SET NULL,
    anki_note_guid    TEXT,
    anki_card_ordinal INT,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (user_word_id, source)
);

CREATE UNIQUE INDEX user_word_sources_anki_identity
    ON user_word_sources (user_word_id, anki_note_guid, anki_card_ordinal)
    WHERE source = 'anki';
CREATE INDEX ON user_word_sources (source, user_word_id);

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
    mastery_after   DOUBLE PRECISION,
    created_at      TIMESTAMPTZ      NOT NULL DEFAULT NOW(),
    -- The learner's raw submitted answer (typed string or picked option),
    -- snapshotted so the set-review recap can show "you answered X". Capped
    -- in the app layer; '' for sources that carry no free-form answer
    -- (passive encounters, probes).
    submitted_answer TEXT            NOT NULL DEFAULT ''
);

CREATE INDEX ON evidence_events (user_word_id, created_at);
CREATE INDEX ON evidence_events (review_card_id, created_at);
-- One successful production-grading completion may produce at most one
-- mastery event, even if the worker task is delivered more than once.
CREATE UNIQUE INDEX evidence_events_one_production_attempt
    ON evidence_events (source, source_id)
    WHERE source = 'free_composition';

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
    user_id          UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    lexeme_id        UUID        NOT NULL REFERENCES lexemes(id) ON DELETE CASCADE,
    -- NULL represents an unresolved contextual meaning, not the rank-one
    -- dictionary sense. It is intentionally preserved rather than guessed.
    lexeme_sense_id  UUID        REFERENCES lexeme_senses(id) ON DELETE SET NULL,
    -- Set once an occurrence is promoted to a learner target. Contexts that
    -- cannot be resolved retain their lexeme/contextual gloss with this NULL.
    user_word_id     UUID        REFERENCES user_words(id) ON DELETE CASCADE,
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

CREATE INDEX ON word_contexts (user_id, lexeme_id);
CREATE INDEX ON word_contexts (user_id, lexeme_sense_id);
CREATE INDEX ON word_contexts (text_id);
-- Lets the bulk probe-seeded context backfill (InsertWordContexts) use
-- ON CONFLICT DO NOTHING: a retried job, or overlap with the per-word
-- save-time backfill, must not duplicate a context row for the same
-- (word, text, token) occurrence. NULLs in user_word_id are already
-- distinct from each other under a unique index, so no partial WHERE
-- is needed.
CREATE UNIQUE INDEX word_contexts_user_word_text_position_key
  ON word_contexts (user_word_id, text_id, token_position);

CREATE TABLE text_transcript_turns (
    text_id UUID NOT NULL REFERENCES texts(id) ON DELETE CASCADE,
    position INT NOT NULL,
    speaker INT NOT NULL CHECK (speaker > 0),
    start_millis INT NOT NULL CHECK (start_millis >= 0),
    end_millis INT NOT NULL CHECK (end_millis >= start_millis),
    confidence DOUBLE PRECISION NOT NULL,
    content TEXT NOT NULL,
    PRIMARY KEY (text_id, position)
);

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

CREATE TABLE practice_sessions (
    id             UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id        UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    language       TEXT        NOT NULL,
    status         TEXT        NOT NULL DEFAULT 'active'
                               CHECK (status IN ('active', 'completed')),
    anchor_text_id UUID        REFERENCES texts(id) ON DELETE SET NULL,
    anchor_title   TEXT        NOT NULL DEFAULT '',
    total_items    INT         NOT NULL CHECK (total_items > 0),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    completed_at   TIMESTAMPTZ
);

CREATE UNIQUE INDEX practice_sessions_one_active_per_language
    ON practice_sessions (user_id, language)
    WHERE status = 'active';
CREATE INDEX practice_sessions_user_created_at
    ON practice_sessions (user_id, created_at DESC);

CREATE TABLE production_attempts (
    id                    UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id            UUID        NOT NULL REFERENCES practice_sessions(id) ON DELETE CASCADE,
    user_id               UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    user_word_id          UUID        NOT NULL REFERENCES user_words(id) ON DELETE CASCADE,
    language              TEXT        NOT NULL,
    feedback_language     TEXT        NOT NULL DEFAULT 'en',
    target_lemma          TEXT        NOT NULL,
    target_translation    TEXT        NOT NULL,
    source_sentence       TEXT        NOT NULL DEFAULT '',
    answer                TEXT        NOT NULL DEFAULT '',
    status                TEXT        NOT NULL DEFAULT 'draft'
                                      CHECK (status IN ('draft', 'queued', 'grading', 'graded', 'failed', 'skipped')),
    target_use_outcome    DOUBLE PRECISION CHECK (target_use_outcome BETWEEN 0 AND 1),
    task_fulfilled        BOOLEAN,
    detail_bonus          BOOLEAN     NOT NULL DEFAULT FALSE,
    ambition_bonus        BOOLEAN     NOT NULL DEFAULT FALSE,
    total_points          SMALLINT    CHECK (total_points BETWEEN 0 AND 5),
    feedback              TEXT        NOT NULL DEFAULT '',
    correction            TEXT        NOT NULL DEFAULT '',
    evidence              JSONB       NOT NULL DEFAULT '{}',
    model                 TEXT        NOT NULL DEFAULT '',
    prompt_version        TEXT        NOT NULL DEFAULT 'production-grade-v1',
    failure_message       TEXT,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    submitted_at          TIMESTAMPTZ,
    graded_at             TIMESTAMPTZ
);

CREATE INDEX production_attempts_user_created_at
    ON production_attempts (user_id, created_at DESC);

CREATE TABLE practice_session_items (
    id                    UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id            UUID        NOT NULL REFERENCES practice_sessions(id) ON DELETE CASCADE,
    position              INT         NOT NULL CHECK (position >= 0),
    review_card_id        UUID        REFERENCES review_cards(id) ON DELETE SET NULL,
    section               TEXT        NOT NULL CHECK (section IN ('warmup', 'focus', 'production', 'transfer')),
    was_new               BOOLEAN     NOT NULL DEFAULT FALSE,
    card_payload          JSONB       NOT NULL,
    completed_at          TIMESTAMPTZ,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    item_type             TEXT        NOT NULL DEFAULT 'review'
                                      CHECK (item_type IN ('review', 'production')),
    production_attempt_id UUID        REFERENCES production_attempts(id) ON DELETE SET NULL,
    UNIQUE (session_id, position),
    UNIQUE (session_id, review_card_id),
    CONSTRAINT practice_session_items_target_check CHECK (
        (item_type = 'review' AND production_attempt_id IS NULL)
        OR
        (item_type = 'production' AND review_card_id IS NULL AND production_attempt_id IS NOT NULL)
    )
);

CREATE INDEX practice_session_items_session_position
    ON practice_session_items (session_id, position);
CREATE UNIQUE INDEX practice_session_items_production_attempt_key
    ON practice_session_items (production_attempt_id)
    WHERE production_attempt_id IS NOT NULL;

CREATE TABLE practice_session_passages (
    session_id         UUID             NOT NULL REFERENCES practice_sessions(id) ON DELETE CASCADE,
    text_id            UUID             NOT NULL REFERENCES texts(id) ON DELETE CASCADE,
    known_share_before DOUBLE PRECISION NOT NULL DEFAULT 0
                                        CHECK (known_share_before BETWEEN 0 AND 1),
    created_at         TIMESTAMPTZ      NOT NULL DEFAULT NOW(),
    PRIMARY KEY (session_id, text_id)
);

CREATE INDEX practice_session_passages_text_id
    ON practice_session_passages (text_id);

CREATE TABLE product_feedback (
    id          UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     UUID        NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    category    TEXT        NOT NULL
                            CHECK (category IN ('bug', 'idea', 'confusing', 'other')),
    message     TEXT        NOT NULL
                            CHECK (char_length(message) BETWEEN 1 AND 4000),
    route       TEXT        NOT NULL DEFAULT ''
                            CHECK (char_length(route) <= 500),
    language    TEXT        NOT NULL
                            CHECK (char_length(language) BETWEEN 1 AND 35),
    source      TEXT        NOT NULL
                            CHECK (source IN ('desktop_menu', 'mobile_sheet')),
    reviewed_at TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX product_feedback_unreviewed_created_at
    ON product_feedback (created_at DESC)
    WHERE reviewed_at IS NULL;

CREATE TABLE welcome_lessons (
    id              UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    version         TEXT        NOT NULL UNIQUE,
    language        TEXT        NOT NULL,
    target_language TEXT        NOT NULL,
    title           TEXT        NOT NULL,
    payload         JSONB       NOT NULL,
    audio_asset_id  UUID        REFERENCES audio_assets(id) ON DELETE RESTRICT,
    active          BOOLEAN     NOT NULL DEFAULT FALSE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX welcome_lessons_active_pair
    ON welcome_lessons (language, target_language)
    WHERE active;

CREATE TABLE welcome_provisions (
    user_id    UUID        PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    lesson_id  UUID        NOT NULL REFERENCES welcome_lessons(id),
    text_id    UUID        UNIQUE REFERENCES texts(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- +goose StatementBegin
CREATE FUNCTION protect_welcome_payload() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF (NEW.version, NEW.language, NEW.target_language, NEW.title, NEW.payload, NEW.audio_asset_id)
       IS DISTINCT FROM (OLD.version, OLD.language, OLD.target_language, OLD.title, OLD.payload, OLD.audio_asset_id) THEN
        RAISE EXCEPTION 'welcome lessons are immutable; prepare a new version';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER welcome_payload_immutable BEFORE UPDATE ON welcome_lessons
FOR EACH ROW EXECUTE FUNCTION protect_welcome_payload();

-- +goose Down
-- Every DROP is CASCADE so this block is order-independent. The tables
-- here FK into each other several ways (text_tokens -> lexeme_senses,
-- vocab_probe_responses -> vocab_probe_items, ...), and keeping a hand-
-- maintained topological order correct through every edit to the Up
-- section above proved not to work -- a stale order fails the reset
-- outright, halfway through, leaving a half-dropped schema. CASCADE can
-- only reach objects that are already on this list, since the whole
-- schema is listed.
DROP TABLE IF EXISTS welcome_provisions CASCADE;
DROP TABLE IF EXISTS welcome_lessons CASCADE;
DROP FUNCTION IF EXISTS protect_welcome_payload();
DROP TABLE IF EXISTS product_feedback CASCADE;
DROP TABLE IF EXISTS practice_session_passages CASCADE;
DROP TABLE IF EXISTS practice_session_items CASCADE;
DROP TABLE IF EXISTS production_attempts CASCADE;
DROP TABLE IF EXISTS practice_sessions CASCADE;
DROP TABLE IF EXISTS chat_messages CASCADE;
DROP TYPE IF EXISTS chat_message_role;
-- The IF EXISTS on review_events keeps this development reset compatible
-- with databases created before the evidence_events rename.
DROP TABLE IF EXISTS evidence_events CASCADE;
DROP TABLE IF EXISTS review_events CASCADE;
DROP TABLE IF EXISTS review_cards CASCADE;
DROP TABLE IF EXISTS word_mastery CASCADE;
DROP TABLE IF EXISTS word_contexts CASCADE;
DROP TABLE IF EXISTS user_word_sources CASCADE;
DROP TABLE IF EXISTS user_words CASCADE;
DROP TABLE IF EXISTS user_lemma_probe_evidence CASCADE;
DROP TABLE IF EXISTS vocab_probe_responses CASCADE;
DROP TABLE IF EXISTS vocab_probe_items CASCADE;
DROP TABLE IF EXISTS vocab_probe_sessions CASCADE;
DROP TABLE IF EXISTS user_vocab_ability CASCADE;
DROP TABLE IF EXISTS probe_lexemes CASCADE;
DROP TABLE IF EXISTS lemma_pseudowords CASCADE;
DROP TABLE IF EXISTS lexeme_senses CASCADE;
DROP TABLE IF EXISTS lexemes CASCADE;
DROP TABLE IF EXISTS lexeme_frequencies CASCADE;
DROP TABLE IF EXISTS lemma_frequencies CASCADE;
DROP TABLE IF EXISTS pronunciation_attempts CASCADE;
DROP TABLE IF EXISTS text_token_audio_timings CASCADE;
DROP TABLE IF EXISTS audio_transcript_words CASCADE;
DROP TABLE IF EXISTS text_audio_tracks CASCADE;
DROP TABLE IF EXISTS audio_assets CASCADE;
DROP TABLE IF EXISTS text_sentence_translations CASCADE;
DROP TABLE IF EXISTS text_transcript_turns CASCADE;
DROP TABLE IF EXISTS text_tokens CASCADE;
DROP TABLE IF EXISTS texts CASCADE;
DROP TABLE IF EXISTS threads CASCADE;
DROP TABLE IF EXISTS credentials CASCADE;
DROP TYPE IF EXISTS credential_type;
DROP TABLE IF EXISTS users CASCADE;
