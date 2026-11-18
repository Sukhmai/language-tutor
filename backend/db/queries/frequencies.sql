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
-- for it. A dictionary refresh retires provisional rows to "rejected" and
-- moves their ranks out of the active range, retaining historical IDs while
-- keeping the active lists disjoint.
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
