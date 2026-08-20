-- name: GetLemmaFrequencies :many
SELECT lemma, frequency, rank
FROM lemma_frequencies
WHERE language = $1 AND lemma = ANY(@lemmas::text[]);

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
-- Also used, without any sentence context at all, by internal/api/vocab.go
-- to fill in a default translation for words with no word_contexts row
-- (e.g. probe-seeded ones -- see SeedProvisionalKnownWords). There, the pos
-- group itself is chosen arbitrarily (alphabetically first) rather than
-- from context, since there's no occurrence to disambiguate against --
-- lemma_senses has no cross-POS ranking to fall back on. Same spirit as
-- the documented homographic-lemma limitation in internal/vocab/probe.go:
-- a deterministic best-effort default, not a claim about which sense is
-- actually more common.
SELECT lemma, pos, sense_rank, translation FROM lemma_senses
WHERE language = $1 AND lemma = ANY(@lemmas::text[])
ORDER BY lemma, pos, sense_rank;

-- name: GetLemmaFrequenciesUpToRank :many
-- Every real lemma within a completed vocab probe's provisional-confidence
-- zone, fetched so the caller can compute each one's prior and verification
-- schedule from its exact rank.
SELECT lemma, rank FROM lemma_frequencies
WHERE language = $1 AND rank <= $2
ORDER BY rank;

-- name: SeedProvisionalKnownWords :many
-- Materializes the probe's provisional confidence in user_words. FSRS state
-- is created separately in review_cards and evidence is not fabricated for
-- inferred words.
INSERT INTO user_words (user_id, language, lemma, status, mastery_score, next_review_at, next_review_mode)
SELECT
    $1, $2, l.lemma, s.status, m.mastery_score, nr.next_review_at, 'recognition'
FROM unnest(sqlc.arg(lemmas)::text[]) WITH ORDINALITY AS l(lemma, ord)
JOIN unnest(sqlc.arg(statuses)::text[]) WITH ORDINALITY AS s(status, ord) USING (ord)
JOIN unnest(sqlc.arg(mastery_scores)::float8[]) WITH ORDINALITY AS m(mastery_score, ord) USING (ord)
JOIN unnest(sqlc.arg(next_review_ats)::timestamptz[]) WITH ORDINALITY AS nr(next_review_at, ord) USING (ord)
ON CONFLICT (user_id, language, lemma) DO NOTHING
RETURNING id, lemma;

-- name: ListProbeOwnedWordRanks :many
SELECT uw.id AS user_word_id, uw.lemma, pl.rank
FROM user_word_sources uws
JOIN user_words uw ON uw.id = uws.user_word_id
JOIN probe_lexemes pl ON pl.language = uw.language AND pl.lemma = uw.lemma
WHERE uws.source = 'probe' AND uw.user_id = $1 AND uw.language = $2
ORDER BY pl.rank;

-- name: InsertProbeWordSources :exec
INSERT INTO user_word_sources (user_word_id, source, probe_session_id)
SELECT id, 'probe', sqlc.arg(probe_session_id)::uuid
FROM unnest(sqlc.arg(user_word_ids)::uuid[]) AS ids(id)
ON CONFLICT (user_word_id, source) DO NOTHING;
