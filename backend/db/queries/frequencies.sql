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
-- (e.g. probe-seeded ones -- see SeedGraduatedKnownWords). There, the pos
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
-- Every real lemma within a completed vocab probe's graduated seed zone
-- (see internal/vocab/probe.go's ComputeSeedZone/MasteryScoreForRank),
-- fetched so the caller can compute each one's own mastery_score/schedule
-- from its exact rank before the bulk seed insert (SeedGraduatedKnownWords).
SELECT lemma, rank FROM lemma_frequencies
WHERE language = $1 AND rank <= $2
ORDER BY rank;

-- name: SeedGraduatedKnownWords :execrows
-- Graduated seed from a completed vocab probe (see
-- internal/vocab/probe.go's ComputeSeedZone/MasteryScoreForRank): each
-- lemma gets its own mastery_score/status/stability/schedule computed
-- from its rank (1.0/known for confidently-below-lower-bound ranks,
-- tapering via the Rasch curve up to the midpoint), rather than one flat
-- value for every seeded row -- see UpdateUserWordReview for the
-- normal-review equivalent this mirrors so seeded rows aren't re-surfaced
-- as new/due and don't misrender as unlearned in the reading view.
-- Doesn't touch any word the user already has a learning/known status for
-- (DO NOTHING, not an upsert).
INSERT INTO user_words (
    user_id, language, lemma, status, mastery_score, fsrs_state,
    stability, difficulty, reps, lapses, scheduled_days,
    next_review_at, last_reviewed_at
)
SELECT
    $1, $2, l.lemma, s.status, m.mastery_score, $3,
    st.stability, $4, $5, $6, sd.scheduled_days,
    nr.next_review_at, $7
FROM unnest(sqlc.arg(lemmas)::text[]) WITH ORDINALITY AS l(lemma, ord)
JOIN unnest(sqlc.arg(statuses)::text[]) WITH ORDINALITY AS s(status, ord) USING (ord)
JOIN unnest(sqlc.arg(mastery_scores)::float8[]) WITH ORDINALITY AS m(mastery_score, ord) USING (ord)
JOIN unnest(sqlc.arg(stabilities)::float8[]) WITH ORDINALITY AS st(stability, ord) USING (ord)
JOIN unnest(sqlc.arg(scheduled_days_list)::int[]) WITH ORDINALITY AS sd(scheduled_days, ord) USING (ord)
JOIN unnest(sqlc.arg(next_review_ats)::timestamptz[]) WITH ORDINALITY AS nr(next_review_at, ord) USING (ord)
ON CONFLICT (user_id, language, lemma) DO NOTHING;
