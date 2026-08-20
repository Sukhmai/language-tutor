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
    false_alarm_rate = $4,
    completed_at = NOW(),
    model_version = 'sequential-rash-v1'
WHERE id = $1 AND user_id = $5 AND completed_at IS NULL
RETURNING *;

-- name: CreateVocabProbeItems :copyfrom
INSERT INTO vocab_probe_items (session_id, item_type, lemma_or_form, difficulty, display_order)
VALUES ($1, $2, $3, $4, $5);

-- name: ListVocabProbeItems :many
SELECT id, item_type, lemma_or_form, difficulty, display_order
FROM vocab_probe_items
WHERE session_id = $1
ORDER BY display_order;

-- name: GetPendingVocabProbeItemsForSubmit :many
-- Locks the owning session and its immutable item manifest so only one
-- complete, user-owned submission can be accepted.
SELECT pi.id, pi.item_type, pi.lemma_or_form, pi.difficulty, pi.display_order
FROM vocab_probe_items pi
JOIN vocab_probe_sessions ps ON ps.id = pi.session_id
WHERE ps.id = $1 AND ps.user_id = $2 AND ps.language = $3 AND ps.completed_at IS NULL
ORDER BY pi.display_order
FOR UPDATE OF ps, pi;

-- name: SampleProbeLexemesInRankRange :many
-- Stratified real-word items for one probe batch band: a random sample of
-- probe-eligible lemmas within [min_rank, max_rank), used as the "real word"
-- half of a Yes/No probe batch. probe_lexemes has its own dense rank, so
-- names/subtitle noise cannot distort the shared IRT difficulty axis.
SELECT lemma, rank FROM probe_lexemes
WHERE language = $1 AND rank >= @min_rank::int AND rank < @max_rank::int
ORDER BY random()
LIMIT $2;

-- name: GetProbeLexemes :many
-- Resolves client-returned real forms only against the server's eligible
-- probe population; arbitrary frequency-dictionary entries are not valid
-- probe responses.
SELECT lemma, rank FROM probe_lexemes
WHERE language = $1 AND lemma = ANY(@lemmas::text[]);

-- name: GetProbeLexemesUpToRank :many
-- Every eligible lemma within a completed probe's provisional-confidence
-- zone. This same population is used for both sampling and bulk seeding.
SELECT lemma, rank FROM probe_lexemes
WHERE language = $1 AND rank <= $2
ORDER BY rank;

-- name: GetMaxProbeLexemeRank :one
-- The populated eligible pool defines the upper end of the probe's dense
-- rank scale. It may be smaller than the product-level ProbeMaxRank cap.
SELECT COALESCE(MAX(rank), 0)::int AS rank
FROM probe_lexemes
WHERE language = $1;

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

-- name: GetUserVocabAbilityForUpdate :one
SELECT * FROM user_vocab_ability
WHERE user_id = $1 AND language = $2
FOR UPDATE;

-- name: InsertVocabProbeResponses :copyfrom
INSERT INTO vocab_probe_responses (user_id, language, item_type, lemma_or_form, difficulty, known, session_id, probe_item_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);
