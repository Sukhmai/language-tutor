-- Queries backing the Yes/No vocab probe (see internal/vocab/probe.go,
-- internal/vocab/irt). Split out from vocab.sql/frequencies.sql to keep
-- those files scoped to their existing concerns.

-- name: CreateVocabProbeSession :one
INSERT INTO vocab_probe_sessions (user_id, language)
VALUES ($1, $2)
RETURNING *;

-- name: CompleteVocabProbeSession :one
UPDATE vocab_probe_sessions
SET theta = $2,
    theta_se = $3,
    false_alarm_rate = $4
WHERE id = $1 AND user_id = $5
RETURNING *;

-- name: SampleLemmasInRankRange :many
-- Stratified real-word items for one probe batch band: a random sample of
-- lemmas within [min_rank, max_rank), used as the "real word" half of a
-- Yes/No probe batch (see vocab.SampleProbeBatch).
SELECT lemma, rank FROM lemma_frequencies
WHERE language = $1 AND rank >= @min_rank::int AND rank < @max_rank::int
ORDER BY random()
LIMIT $2;

-- name: SamplePseudowordsByDifficulty :many
-- Stratified pseudoword items for one probe batch band, matched to the
-- same difficulty range as the real words sampled for that band (see
-- SampleLemmasInRankRange) so the two item types sit on one shared axis.
SELECT form, difficulty FROM lemma_pseudowords
WHERE language = $1 AND difficulty >= @min_difficulty::float8 AND difficulty < @max_difficulty::float8
ORDER BY random()
LIMIT $2;

-- name: GetPseudowordDifficulties :many
-- Re-derives pseudoword difficulty server-side at submit time rather than
-- trusting a client-supplied value -- same trust boundary as
-- GetLemmaFrequencies for real words.
SELECT form, difficulty FROM lemma_pseudowords
WHERE language = $1 AND form = ANY(@forms::text[]);

-- name: UpsertUserVocabAbility :exec
INSERT INTO user_vocab_ability (user_id, language, theta, theta_se, false_alarm_rate, updated_at)
VALUES ($1, $2, $3, $4, $5, NOW())
ON CONFLICT (user_id, language) DO UPDATE SET
    theta            = EXCLUDED.theta,
    theta_se         = EXCLUDED.theta_se,
    false_alarm_rate = EXCLUDED.false_alarm_rate,
    updated_at       = EXCLUDED.updated_at;

-- name: GetUserVocabAbility :one
SELECT * FROM user_vocab_ability WHERE user_id = $1 AND language = $2;

-- name: InsertVocabProbeResponses :copyfrom
INSERT INTO vocab_probe_responses (user_id, language, item_type, lemma_or_form, difficulty, known, session_id)
VALUES ($1, $2, $3, $4, $5, $6, $7);
