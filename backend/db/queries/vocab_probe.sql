-- Queries backing the Yes/No vocab probe (see internal/vocab/probe.go,
-- internal/vocab/irt). Split out from vocab.sql/frequencies.sql to keep
-- those files scoped to their existing concerns.

-- name: CreateVocabProbeSession :one
INSERT INTO vocab_probe_sessions (user_id, language, target_language, batch_size)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: GetVocabProbeSessionForUpdate :one
-- Locks the session row so a round's interim fit and item allocation can't
-- race a concurrent submission of the same session.
SELECT * FROM vocab_probe_sessions
WHERE id = $1 AND user_id = $2 AND language = $3 AND target_language = $4 AND completed_at IS NULL
FOR UPDATE;

-- name: AdvanceVocabProbeSessionRound :one
-- Moves a session to its next round after an interim (non-final) round's
-- responses have been recorded and the next round's items allocated.
UPDATE vocab_probe_sessions
SET round = round + 1
WHERE id = $1 AND user_id = $2 AND completed_at IS NULL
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
INSERT INTO vocab_probe_items (session_id, item_type, lemma_or_form, difficulty, display_order, round)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: ListVocabProbeItems :many
SELECT id, item_type, lemma_or_form, difficulty, display_order
FROM vocab_probe_items
WHERE session_id = $1
ORDER BY display_order;

-- name: ListVocabProbeItemsForRound :many
-- Fetches the manifest rows (with server-assigned ids) for one round's
-- just-inserted items, to return to the client as the next batch to answer.
SELECT id, item_type, lemma_or_form, difficulty, display_order
FROM vocab_probe_items
WHERE session_id = $1 AND round = $2
ORDER BY display_order;

-- name: GetPendingVocabProbeItemsForSubmit :many
-- Locks the owning session and one round's immutable item manifest so only
-- one complete, user-owned submission of that round can be accepted.
SELECT pi.id, pi.item_type, pi.lemma_or_form, pi.difficulty, pi.display_order
FROM vocab_probe_items pi
JOIN vocab_probe_sessions ps ON ps.id = pi.session_id
WHERE ps.id = $1 AND ps.user_id = $2 AND ps.language = $3 AND ps.completed_at IS NULL AND pi.round = $4
ORDER BY pi.display_order
FOR UPDATE OF ps, pi;

-- name: GetVocabProbeResponsesForSession :many
-- All persisted responses across every round of a session, used to fit the
-- final ability estimate and false-alarm rate against the complete evidence
-- rather than just the last round's.
SELECT item_type, difficulty, known
FROM vocab_probe_responses
WHERE session_id = $1 AND user_id = $2;

-- name: SampleProbeLexemesInRankRange :many
-- Stratified real-word items for one probe batch band: a random sample of
-- probe-eligible lemmas within [min_rank, max_rank), used as the "real word"
-- half of a Yes/No probe batch. probe_lexemes has its own dense rank, so
-- names/subtitle noise cannot distort the shared IRT difficulty axis.
-- exclude_lemmas keeps a later round from re-sampling a lemma round 1
-- already asked about in this same session (vocab_probe_items has a
-- per-session uniqueness constraint on lemma_or_form); pass an empty (not
-- nil) slice when there's nothing to exclude.
SELECT lemma, rank FROM probe_lexemes
WHERE language = $1 AND rank >= @min_rank::int AND rank < @max_rank::int
  AND lemma <> ALL(@exclude_lemmas::text[])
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
-- exclude_forms mirrors SampleProbeLexemesInRankRange's exclude_lemmas --
-- pass an empty (not nil) slice when there's nothing to exclude.
SELECT form, difficulty FROM lemma_pseudowords
WHERE language = $1 AND difficulty >= @min_difficulty::float8 AND difficulty < @max_difficulty::float8
  AND form <> ALL(@exclude_forms::text[])
ORDER BY random()
LIMIT $2;

-- name: GetPseudowordDifficulties :many
-- Re-derives pseudoword difficulty server-side at submit time rather than
-- trusting a client-supplied value -- same trust boundary as
-- GetLemmaFrequencies for real words.
SELECT form, difficulty FROM lemma_pseudowords
WHERE language = $1 AND form = ANY(@forms::text[]);

-- name: UpsertUserVocabAbility :exec
INSERT INTO user_vocab_ability (user_id, language, target_language, theta, theta_se, false_alarm_rate, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, NOW())
ON CONFLICT (user_id, language, target_language) DO UPDATE SET
    theta            = EXCLUDED.theta,
    theta_se         = EXCLUDED.theta_se,
    false_alarm_rate = EXCLUDED.false_alarm_rate,
    updated_at       = EXCLUDED.updated_at;

-- name: GetUserVocabAbility :one
SELECT * FROM user_vocab_ability WHERE user_id = $1 AND language = $2 AND target_language = $3;

-- name: GetUserVocabAbilityForUpdate :one
SELECT * FROM user_vocab_ability
WHERE user_id = $1 AND language = $2 AND target_language = $3
FOR UPDATE;

-- name: InsertVocabProbeResponses :copyfrom
INSERT INTO vocab_probe_responses (user_id, language, target_language, item_type, lemma_or_form, difficulty, known, session_id, probe_item_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: ListProbeItemGlosses :many
-- POS + short gloss for each real-word probe lemma, revealed after the item is
-- answered. Uses the lemma's primary lexeme (the same single target the probe
-- seeds a verification card for) and its best canonical sense; a lemma with no
-- sense yet gets an empty gloss and the caller shows the POS alone.
SELECT l.lemma, l.pos, COALESCE(s.translation, '')::text AS translation
FROM lexemes l
LEFT JOIN LATERAL (
    SELECT ls.translation FROM lexeme_senses ls
    WHERE ls.lexeme_id = l.id AND ls.target_language = @target_language::text
      AND ls.status = 'canonical'
    ORDER BY ls.sense_rank
    LIMIT 1
) s ON TRUE
WHERE l.language = $1 AND l.is_primary_lemma AND l.lemma = ANY(@lemmas::text[]);

-- name: ListVocabProbeSessionItems :many
-- Read-only (no row locks) view of a live session's manifest, for the meter's
-- interim estimate. Scoped to the owner and to sessions still in progress.
SELECT pi.id, pi.item_type, pi.difficulty, pi.round
FROM vocab_probe_items pi
JOIN vocab_probe_sessions ps ON ps.id = pi.session_id
WHERE ps.id = $1 AND ps.user_id = $2 AND ps.language = $3 AND ps.target_language = $4
  AND ps.completed_at IS NULL;

-- name: GetVocabProbeSessionRound :one
SELECT round FROM vocab_probe_sessions
WHERE id = $1 AND user_id = $2 AND language = $3 AND target_language = $4 AND completed_at IS NULL;

-- name: GetVocabProbeHistory :one
-- Completed checks for one course, for the /vocab card's status block.
SELECT COUNT(*)::int AS probe_count, MAX(completed_at)::timestamptz AS last_completed_at
FROM vocab_probe_sessions
WHERE user_id = $1 AND language = $2 AND target_language = $3 AND completed_at IS NOT NULL;
