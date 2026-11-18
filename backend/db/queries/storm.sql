-- name: ListStormPool :many
-- Every probe lemma (names and subtitle noise already removed) that has at
-- least one canonical sense in the gloss language, with all those senses in
-- rank order. Loaded once per (language, target_language) and cached by the
-- API process; the ramp picks from it in memory.
SELECT pl.lemma, pl.rank, l.pos,
       array_agg(ls.translation ORDER BY ls.sense_rank)::text[] AS senses
FROM probe_lexemes pl
JOIN lexemes l
  ON l.language = pl.language AND l.lemma = pl.lemma AND l.is_primary_lemma
JOIN lexeme_senses ls
  ON ls.lexeme_id = l.id AND ls.target_language = @target_language::text
 AND ls.status = 'canonical'
WHERE pl.language = @language::text
GROUP BY pl.lemma, pl.rank, l.pos
ORDER BY pl.rank;

-- name: InsertStormRun :one
INSERT INTO storm_runs (user_id, language, target_language, words)
VALUES ($1, $2, $3, $4)
RETURNING id;

-- name: GetStormRunForUser :one
SELECT id, language, target_language, words, finished_at
FROM storm_runs
WHERE id = $1 AND user_id = $2;

-- name: FinishStormRun :execrows
UPDATE storm_runs
SET score = @score, best_streak = @best_streak, answered = @answered,
    results = @results, finished_at = NOW()
WHERE id = @id AND user_id = @user_id AND finished_at IS NULL;

-- name: GetStormHighscores :one
-- Best finished score overall and since each calendar boundary. The bounds
-- are computed in Go in the learner's timezone (week starts Monday).
SELECT
  COALESCE(MAX(score), 0)::int AS all_time,
  COALESCE(MAX(score) FILTER (WHERE finished_at >= @month_start::timestamptz), 0)::int AS month,
  COALESCE(MAX(score) FILTER (WHERE finished_at >= @week_start::timestamptz), 0)::int AS week,
  COALESCE(MAX(score) FILTER (WHERE finished_at >= @day_start::timestamptz), 0)::int AS today
FROM storm_runs
WHERE user_id = @user_id AND language = @language AND finished_at IS NOT NULL
  AND id <> @exclude_run_id::uuid;

-- name: ListStormUserWords :many
-- The learner's saved word for each run lemma, preferring the primary
-- lexeme when they hold more than one part of speech.
SELECT DISTINCT ON (l.lemma) l.lemma, uw.id
FROM user_words uw
JOIN lexemes l ON l.id = uw.lexeme_id
WHERE uw.user_id = @user_id AND l.language = @language::text
  AND l.lemma = ANY(@lemmas::text[])
ORDER BY l.lemma, l.is_primary_lemma DESC, uw.created_at;

-- name: ListStormLexemes :many
-- The primary lexeme behind each run lemma (the same one ListStormPool drew
-- from), so FinishStorm can save the word and record evidence on it.
SELECT DISTINCT ON (l.lemma) l.lemma, l.id
FROM lexemes l
WHERE l.language = @language::text AND l.is_primary_lemma
  AND l.lemma = ANY(@lemmas::text[])
ORDER BY l.lemma, l.id;
