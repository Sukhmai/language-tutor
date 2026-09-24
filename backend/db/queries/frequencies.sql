-- name: GetLemmaFrequencies :many
SELECT lemma, frequency, rank
FROM lemma_frequencies
WHERE language = $1 AND lemma = ANY(@lemmas::text[]);

-- name: GetLexemeFrequencies :many
-- Resolve every requested (lemma, POS) pair in one batch. When the sampled
-- corpus has no POS split for a lemma, return the lemma total/rank as the
-- documented fallback so callers always get a usable frequency value.
SELECT
  requested.lemma::text AS lemma,
  requested_pos.pos::text AS pos,
  COALESCE(lxf.pos_share * lf.frequency, lf.frequency, 0)::float8 AS frequency,
  COALESCE(lxf.rank, lf.rank, 0)::int AS rank
FROM unnest(sqlc.arg(lemmas)::text[]) WITH ORDINALITY AS requested(lemma, ord)
JOIN unnest(sqlc.arg(poses)::text[]) WITH ORDINALITY AS requested_pos(pos, ord) USING (ord)
LEFT JOIN lemma_frequencies lf
  ON lf.language = sqlc.arg(language)::text AND lf.lemma = requested.lemma
LEFT JOIN lexeme_frequencies lxf
  ON lxf.language = lf.language
 AND lxf.lemma = requested.lemma
 AND lxf.pos = requested_pos.pos
ORDER BY requested.ord;

-- name: UpsertLexemes :many
-- Lexeme identity is broader than dictionary coverage. The analyzer can
-- identify a lemma/POS pair even when the offline sense dictionary has no
-- definition for it, so materialize those identities too. A no-op update on
-- conflict makes this safe to call during every analysis retry while
-- preserving the seed-only is_primary_lemma flag.
INSERT INTO lexemes (language, lemma, pos)
SELECT $1, requested.lemma, requested_pos.pos
FROM unnest(sqlc.arg(lemmas)::text[]) WITH ORDINALITY AS requested(lemma, ord)
JOIN unnest(sqlc.arg(poses)::text[]) WITH ORDINALITY AS requested_pos(pos, ord)
  USING (ord)
WHERE requested.lemma <> '' AND requested_pos.pos <> 'PUNCT'
ON CONFLICT (language, lemma, pos) DO UPDATE SET
  lemma = EXCLUDED.lemma
RETURNING *;

-- name: UpsertLemmaFrequency :exec
INSERT INTO lemma_frequencies (language, lemma, frequency, rank)
VALUES ($1, $2, $3, $4)
ON CONFLICT (language, lemma) DO UPDATE SET frequency = EXCLUDED.frequency, rank = EXCLUDED.rank;

-- name: GetLemmaSenses :many
-- All senses for the given lemmas, across every pos, ordered so
-- sense_rank=1 (primary/most-frequent) comes first within each
-- (lemma, pos) group. Callers group rows by (lemma, pos) in application
-- code: the first row per group is the instant default translation, and a
-- group with more than one row is ambiguous -- resolved from sentence
-- context by an LLM call instead of trusting sense_rank=1 blindly.
--
-- Only internal/text uses this. Probe-seeded words carry their own
-- translation snapshot on user_words and do not come back through here.
--
-- Provisional LLM senses come back alongside the dictionary ones, tagged by
-- source so the caller can keep them in a separate list. Without them, a
-- lemma the dictionary doesn't cover pays a fresh LLM call in every text
-- forever, even though a previous text already generated and stored senses
-- for it. They cannot collide with dictionary senses within a lexeme --
-- lexeme_senses is UNIQUE (lexeme_id, sense_rank), so provisional rows only
-- ever exist for lexemes with no dictionary entry at all.
SELECT l.lemma, l.pos, s.id AS lexeme_sense_id, s.sense_rank, s.translation, s.source
FROM lexeme_senses s
JOIN lexemes l ON l.id = s.lexeme_id
WHERE l.language = sqlc.arg(language)::text
  AND s.target_language = sqlc.arg(target_language)::text
  AND l.lemma = ANY(@lemmas::text[])
  AND (
    (s.source = 'dictionary' AND s.status = 'canonical')
    OR (s.source = 'llm' AND s.status = 'provisional')
  )
ORDER BY l.lemma, l.pos, s.source, s.sense_rank;

-- name: UpsertProvisionalLexemeSenses :many
-- LLM-generated senses are keyed by lexeme and rank so retries reuse the same
-- provisional rows instead of creating a new sense for every text.
--
-- An existing row is never rewritten. A sense row is an identity: text_tokens,
-- word_contexts and user_words all point at it to record which meaning was
-- read, so changing its translation retroactively changes what a learner is
-- recorded as having learned. Rank 2 of a lexeme could become a different word
-- entirely on the next text that mentioned it. The conflict action therefore
-- assigns the stored translation back to itself -- a no-op write whose only
-- job is to make the existing row visible to RETURNING, which DO NOTHING would
-- not. source and status are left alone too, so a row later promoted to
-- canonical is not demoted back to provisional.
--
-- The callers cooperate: a lexeme that already has senses is offered them to
-- choose from rather than being asked to generate new ones (see
-- senseGroup.offered), so in the normal path there is nothing to conflict
-- with. This clause is what makes that a guarantee rather than a convention.
INSERT INTO lexeme_senses (
  lexeme_id, target_language, sense_key, sense_rank, translation, source, status
)
SELECT
  requested_ids.lexeme_id,
  sqlc.arg(target_language)::text,
  requested_keys.sense_key,
  requested_ranks.sense_rank,
  requested_translations.translation,
  'llm',
  'provisional'
FROM unnest(sqlc.arg(lexeme_ids)::uuid[]) WITH ORDINALITY AS requested_ids(lexeme_id, ord)
JOIN unnest(sqlc.arg(sense_keys)::text[]) WITH ORDINALITY AS requested_keys(sense_key, ord)
  USING (ord)
JOIN unnest(sqlc.arg(sense_ranks)::int[]) WITH ORDINALITY AS requested_ranks(sense_rank, ord)
  USING (ord)
JOIN unnest(sqlc.arg(translations)::text[]) WITH ORDINALITY AS requested_translations(translation, ord)
  USING (ord)
WHERE btrim(requested_translations.translation) <> ''
ON CONFLICT (sense_key) DO UPDATE SET
  translation = lexeme_senses.translation
RETURNING *;

-- name: GetLemmaFrequenciesUpToRank :many
-- Every real lemma within a completed vocab probe's provisional-confidence
-- zone, fetched so the caller can compute each one's prior and verification
-- schedule from its exact rank.
SELECT lemma, rank FROM lemma_frequencies
WHERE language = $1 AND rank <= $2
ORDER BY rank;

-- name: UpsertLemmaProbeEvidence :execrows
-- A Yes/No probe knows only a spelling, not which POS/sense the learner had
-- in mind. Keep that uncertainty at the lemma level; primary-sense cards are
-- merely verification targets created by the caller.
INSERT INTO user_lemma_probe_evidence (user_id, language, target_language, lemma, probability, strength, session_id)
SELECT
  $1, $2, sqlc.arg(target_language)::text, l.lemma, p.probability, s.strength, $3
FROM unnest(sqlc.arg(lemmas)::text[]) WITH ORDINALITY AS l(lemma, ord)
JOIN unnest(sqlc.arg(probabilities)::float8[]) WITH ORDINALITY AS p(probability, ord) USING (ord)
JOIN unnest(sqlc.arg(strengths)::float8[]) WITH ORDINALITY AS s(strength, ord) USING (ord)
ON CONFLICT (user_id, language, target_language, lemma) DO UPDATE SET
  probability = EXCLUDED.probability,
  strength = EXCLUDED.strength,
  session_id = EXCLUDED.session_id,
  updated_at = NOW();

-- name: SeedProvisionalKnownWords :many
-- Materializes the probe's provisional confidence in user_words. FSRS state
-- is created separately in review_cards and evidence is not fabricated for
-- inferred words.
--
-- A Yes/No probe knows only a spelling, so it credits every lexeme that
-- spelling plausibly is: the lemma's primary, plus any other pos holding at
-- least min_pos_share of its corpus occurrences. One word routinely wears
-- several UD tags -- "que" is SCONJ ~70% of the time and PRON ~30%, "todo"
-- splits DET/PRON almost evenly -- and a learner who knows the spelling
-- knows both. Crediting one leaves the rest permanently unknown, which is
-- visible, since text highlighting matches on exact lexeme_id.
--
-- The share floor is what keeps this honest: it credits function-word
-- relabelings while refusing genuine homographs, whose other readings are
-- rare (sobre/NOUN "envelope" 0.015, bajo/NOUN "bass" 0.003, ser/NOUN "a
-- being" 0.003). The primary is always included so a lemma can never seed
-- nothing -- it is itself argmax(pos_share), so it is the best available
-- reading, not an arbitrary one (see lexemes.is_primary_lemma).
--
-- Shares come from the same spaCy model that tags the tokens this is
-- matched against, which is the point: the dictionary lists four pos for
-- "como" but the tagger emits SCONJ for ~all of them, so seeding SCONJ
-- covers real text and seeding the other three would not.
--
-- One row per lexeme, which is the vocabulary unit. Only the lemma's primary
-- lexeme receives a cached review date because SubmitVocabProbe creates its
-- single verification card there; secondary POS rows remain useful vocabulary
-- and mastery records but are not independently scheduled by the probe.
-- sense_rank = 1 only
-- supplies the display snapshot -- alternate *meanings* within a pos are a
-- different claim than alternate syntactic roles, and the probe has no
-- evidence for them, but they no longer need one: knowing the lexeme covers
-- every sense of it, and which senses were actually met is recorded per
-- encounter in word_contexts.
--
-- The sense join is LEFT, not INNER, and accepts an llm/provisional sense
-- alongside a dictionary/canonical one (the same predicate GetLemmaSenses
-- already uses) -- the offline dictionary systematically under-covers
-- closed-class/secondary POS readings (a lemma's DET or PRON reading is far
-- less likely to have a Wiktionary entry than its primary reading), so an
-- INNER join here was silently dropping high-pos_share lexemes the WHERE
-- clause above had already decided to credit. A lexeme with no sense at all
-- still gets seeded, with a blank translation and no lexeme_sense_id --
-- known/inferred status should not wait on a definition existing, and
-- GetSeedZoneLexemesMissingSenses identifies exactly this set so a caller
-- can backfill it asynchronously.
INSERT INTO user_words (
  user_id, lexeme_id, lexeme_sense_id, language, target_language, lemma, pos, translation,
  status, mastery_score, next_review_at, next_review_mode
)
SELECT
    $1, lx.id, ls.id, lx.language, sqlc.arg(target_language)::text, lx.lemma, lx.pos, COALESCE(ls.translation, ''),
    st.status, m.mastery_score,
    CASE WHEN lx.is_primary_lemma THEN nr.next_review_at END,
    'recognition'
FROM unnest(sqlc.arg(lemmas)::text[]) WITH ORDINALITY AS l(lemma, ord)
JOIN unnest(sqlc.arg(statuses)::text[]) WITH ORDINALITY AS st(status, ord) USING (ord)
JOIN unnest(sqlc.arg(mastery_scores)::float8[]) WITH ORDINALITY AS m(mastery_score, ord) USING (ord)
JOIN unnest(sqlc.arg(next_review_ats)::timestamptz[]) WITH ORDINALITY AS nr(next_review_at, ord) USING (ord)
JOIN lexemes lx ON lx.language = $2 AND lx.lemma = l.lemma
LEFT JOIN lexeme_frequencies lxf
  ON lxf.language = lx.language AND lxf.lemma = lx.lemma AND lxf.pos = lx.pos
LEFT JOIN lexeme_senses ls
  ON ls.lexeme_id = lx.id
 AND ls.sense_rank = 1
 AND ls.target_language = sqlc.arg(target_language)::text
 AND (
   (ls.source = 'dictionary' AND ls.status = 'canonical')
   OR (ls.source = 'llm' AND ls.status = 'provisional')
 )
WHERE lx.is_primary_lemma OR lxf.pos_share >= sqlc.arg(min_pos_share)::float8
ON CONFLICT (user_id, lexeme_id, target_language) DO NOTHING
RETURNING id, lemma, lexeme_id;

-- name: GetSeedZoneLexemesMissingSenses :many
-- The same eligibility test as SeedProvisionalKnownWords (is_primary_lemma OR
-- pos_share above the floor), restricted to lexemes with no usable sense at
-- all. This is exactly the set SeedProvisionalKnownWords will seed with a
-- blank translation, and what an async lemma-sense-generation pass needs to
-- fill in.
SELECT lx.id AS lexeme_id, lx.lemma, lx.pos
FROM unnest(sqlc.arg(lemmas)::text[]) AS l(lemma)
JOIN lexemes lx ON lx.language = sqlc.arg(language)::text AND lx.lemma = l.lemma
LEFT JOIN lexeme_frequencies lxf
  ON lxf.language = lx.language AND lxf.lemma = lx.lemma AND lxf.pos = lx.pos
WHERE (lx.is_primary_lemma OR lxf.pos_share >= sqlc.arg(min_pos_share)::float8)
  AND NOT EXISTS (
    SELECT 1 FROM lexeme_senses ls
    WHERE ls.lexeme_id = lx.id
      AND ls.target_language = sqlc.arg(target_language)::text
      AND ls.sense_rank = 1
      AND ((ls.source = 'dictionary' AND ls.status = 'canonical')
        OR (ls.source = 'llm' AND ls.status = 'provisional'))
  );

-- name: GetLexemesByIDsMissingSenses :many
-- Re-checks a specific set of lexeme ids right before spending an LLM call on
-- them -- insurance against two concurrent probes requesting the same
-- lexeme, or a retried task re-generating a sense a previous attempt already
-- wrote. Eligibility (is_primary_lemma/pos_share) was already decided by the
-- caller when it built this id list; this only asks "is it still missing."
SELECT lx.id AS lexeme_id, lx.lemma, lx.pos
FROM lexemes lx
WHERE lx.id = ANY(sqlc.arg(lexeme_ids)::uuid[])
  AND NOT EXISTS (
    SELECT 1 FROM lexeme_senses ls
    WHERE ls.lexeme_id = lx.id
      AND ls.target_language = sqlc.arg(target_language)::text
      AND ls.sense_rank = 1
      AND ((ls.source = 'dictionary' AND ls.status = 'canonical')
        OR (ls.source = 'llm' AND ls.status = 'provisional'))
  );

-- name: ListProbeOwnedWordRanks :many
-- Every probe-created user_word with the rank its prior should be recomputed
-- from. is_primary_lemma rides along so callers can tell the lemma's single
-- verification target apart from the other lexemes seeded for the same
-- spelling -- mastery priors apply to all of them, review cards to one.
SELECT uw.id AS user_word_id, uw.lemma, pl.rank, lx.is_primary_lemma
FROM user_word_sources uws
JOIN user_words uw ON uw.id = uws.user_word_id
JOIN lexemes lx ON lx.id = uw.lexeme_id
JOIN probe_lexemes pl ON pl.language = uw.language AND pl.lemma = uw.lemma
WHERE uws.source = 'probe' AND uw.user_id = $1 AND uw.language = $2
ORDER BY pl.rank;

-- name: InsertProbeWordSources :exec
INSERT INTO user_word_sources (user_word_id, source, probe_session_id)
SELECT id, 'probe', sqlc.arg(probe_session_id)::uuid
FROM unnest(sqlc.arg(user_word_ids)::uuid[]) AS ids(id)
ON CONFLICT (user_word_id, source) DO NOTHING;
