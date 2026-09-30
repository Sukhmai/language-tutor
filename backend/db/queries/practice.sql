-- Practice hub aggregation. All read-only over practice_sessions /
-- practice_session_items / evidence_events / user_words -- no new event
-- tables. evidence_events is joined to session items on review_card_id
-- (both unique per session-item); evidence_events.source_id is a review-card
-- id, not a session id, and is deliberately not relied on here.

-- name: AbandonActivePracticeSession :execrows
-- Marks the one active session completed so the next Begin composes a fresh
-- roster. Rows-affected = 0 means there was nothing to abandon.
UPDATE practice_sessions
SET status = 'completed', completed_at = NOW()
WHERE user_id = $1 AND language = $2 AND status = 'active';

-- name: CreatePracticeSessionPassage :exec
INSERT INTO practice_session_passages (session_id, text_id, known_share_before)
VALUES ($1, $2, $3)
ON CONFLICT (session_id, text_id) DO NOTHING;

-- name: GetTextKnownShares :many
-- Fraction of a passage's distinct dictionary lexemes the learner has moved
-- off "new" (matches buildCoverage in frontend/src/lib/textReport.ts:
-- learning/familiar/strong/known all count toward known share).
SELECT
  tt.text_id,
  COUNT(DISTINCT tt.lexeme_id)::int AS total_lexemes,
  COUNT(DISTINCT tt.lexeme_id) FILTER (
    WHERE uw.status IN ('learning', 'familiar', 'strong', 'known')
  )::int AS known_lexemes
FROM text_tokens tt
LEFT JOIN user_words uw
  ON uw.lexeme_id = tt.lexeme_id AND uw.user_id = @user_id
WHERE tt.text_id = ANY(@text_ids::uuid[])
  AND tt.lexeme_id IS NOT NULL
GROUP BY tt.text_id;

-- name: GetMostRecentPracticeSession :one
SELECT id, created_at, completed_at, anchor_title
FROM practice_sessions
WHERE user_id = $1 AND language = $2
ORDER BY created_at DESC
LIMIT 1;

-- name: GetPracticeSessionByID :one
SELECT id, created_at, completed_at, total_items, anchor_title, anchor_text_id
FROM practice_sessions
WHERE id = $1 AND user_id = $2;

-- name: GetPracticeSetRecap :many
-- One resolved manifest row per review item of a finished set. strength_from
-- is the tier at the set's start (mastery_before of the first in-window
-- scheduled review); strength_to is the tier after the last one. Words with
-- no in-window evidence fall back to the current user_words.status.
WITH sess AS (
  SELECT ps.id, ps.created_at, COALESCE(ps.completed_at, NOW()) AS end_at
  FROM practice_sessions ps
  WHERE ps.id = @session_id AND ps.user_id = @user_id
),
ev AS (
  SELECT ee.review_card_id, ee.created_at, ee.outcome, ee.mastery_after,
    LAG(ee.mastery_after) OVER (PARTITION BY ee.user_word_id ORDER BY ee.created_at, ee.id) AS mastery_before
  FROM evidence_events ee
  JOIN user_words uw ON uw.id = ee.user_word_id
  WHERE uw.user_id = @user_id AND ee.source = 'scheduled_review'
),
sess_ev AS (
  SELECT psi.id AS item_id,
    (array_agg(COALESCE(ev.mastery_before, -1) ORDER BY ev.created_at, ev.mastery_after))[1]::float8 AS mastery_before,
    (array_agg(ev.mastery_after ORDER BY ev.created_at DESC))[1]::float8 AS mastery_after,
    bool_and(ev.outcome >= 1.0)::bool AS all_correct,
    COUNT(*)::int AS ev_count
  FROM practice_session_items psi
  CROSS JOIN sess
  JOIN ev ON ev.review_card_id = psi.review_card_id
    AND ev.created_at >= sess.created_at
    AND ev.created_at <= sess.end_at
  WHERE psi.session_id = sess.id
  GROUP BY psi.id
)
SELECT
  psi.position,
  psi.section,
  psi.item_type,
  COALESCE(uw.id, '00000000-0000-0000-0000-000000000000'::uuid) AS user_word_id,
  COALESCE(uw.lemma, '')::text AS lemma,
  COALESCE(uw.status, '')::text AS status,
  uw.next_review_at,
  COALESCE(se.mastery_before, -1)::float8 AS mastery_before,
  COALESCE(se.mastery_after, -1)::float8 AS mastery_after,
  COALESCE(se.all_correct, TRUE)::bool AS all_correct,
  COALESCE(se.ev_count, 0)::int AS ev_count,
  COALESCE(src.title, '')::text AS source_title,
  COALESCE(src.snippet, '')::text AS example_sentence,
  COALESCE(src.start_offset, 0)::int AS example_sentence_start,
  COALESCE(src.end_offset, 0)::int AS example_sentence_end
FROM practice_session_items psi
LEFT JOIN review_cards rc ON rc.id = psi.review_card_id
LEFT JOIN user_words uw ON uw.id = rc.user_word_id
LEFT JOIN sess_ev se ON se.item_id = psi.id
LEFT JOIN LATERAL (
  SELECT th.title, wc.snippet, wc.start_offset, wc.end_offset
  FROM word_contexts wc
  JOIN texts t ON t.id = wc.text_id
  JOIN threads th ON th.id = t.thread_id
  WHERE wc.user_word_id = uw.id
  ORDER BY wc.created_at DESC
  LIMIT 1
) src ON TRUE
WHERE psi.session_id = @session_id
ORDER BY psi.position;

-- name: GetPracticeSetReviewItems :many
-- Per-exercise breakdown of a finished set: one row per practice_session_items
-- row, ordered by position, for the recap's detail list. Review-item fields
-- come from the terminal (latest) in-window scheduled_review evidence row;
-- production-item fields from the linked production_attempts row. card_payload
-- is returned raw for the caller to rebuild the answer-safe prompt.
WITH sess AS (
  SELECT ps.id, ps.created_at, COALESCE(ps.completed_at, NOW()) AS end_at
  FROM practice_sessions ps
  WHERE ps.id = @session_id AND ps.user_id = @user_id
),
term_ev AS (
  SELECT DISTINCT ON (psi.id)
    psi.id AS item_id,
    ee.skill,
    ee.target_form,
    ee.submitted_answer,
    ee.outcome,
    ee.latency_ms
  FROM practice_session_items psi
  CROSS JOIN sess
  JOIN evidence_events ee ON ee.review_card_id = psi.review_card_id
    AND ee.source = 'scheduled_review'
    AND ee.created_at >= sess.created_at
    AND ee.created_at <= sess.end_at
  WHERE psi.session_id = sess.id
  ORDER BY psi.id, ee.created_at DESC, ee.id DESC
)
SELECT
  psi.position,
  psi.section,
  psi.item_type,
  psi.card_payload,
  COALESCE(uw.id, pa.user_word_id, '00000000-0000-0000-0000-000000000000'::uuid) AS user_word_id,
  COALESCE(uw.lemma, pa.target_lemma, '')::text AS lemma,
  COALESCE(te.skill, '')::text AS skill,
  COALESCE(te.target_form, '')::text AS correct_answer,
  COALESCE(te.submitted_answer, pa.answer, '')::text AS submitted_answer,
  COALESCE(te.outcome, pa.target_use_outcome, 0)::float8 AS outcome,
  COALESCE(te.latency_ms, 0)::int AS latency_ms,
  COALESCE(pa.total_points, 0)::int AS production_points,
  COALESCE(pa.feedback, '')::text AS production_feedback,
  COALESCE(pa.correction, '')::text AS production_correction
FROM practice_session_items psi
LEFT JOIN review_cards rc ON rc.id = psi.review_card_id
LEFT JOIN user_words uw ON uw.id = rc.user_word_id
LEFT JOIN production_attempts pa ON pa.id = psi.production_attempt_id
LEFT JOIN term_ev te ON te.item_id = psi.id
WHERE psi.session_id = @session_id
ORDER BY psi.position;

-- name: GetPracticeSetCounts :one
-- Set count for the rail heading.
SELECT
  COUNT(*)::int AS total_count
FROM practice_sessions ps
WHERE ps.user_id = @user_id AND ps.language = @language;

-- name: GetPracticeSets :many
-- The rail's pick list. Offset pagination (sets are few, dozens to low
-- hundreds). moves_up/down count tier changes during the set; accuracy is over
-- graded review items only.
WITH ev AS (
  SELECT ee.review_card_id, ee.created_at, ee.outcome, ee.latency_ms, ee.mastery_after,
    LAG(ee.mastery_after) OVER (PARTITION BY ee.user_word_id ORDER BY ee.created_at, ee.id) AS mastery_before
  FROM evidence_events ee
  JOIN user_words uw ON uw.id = ee.user_word_id
  WHERE uw.user_id = @user_id AND uw.language = @language AND ee.source = 'scheduled_review'
),
agg AS (
  SELECT psi.session_id,
    AVG(CASE WHEN ev.outcome >= 1.0 THEN 1.0 ELSE 0.0 END)::float8 AS accuracy,
    COALESCE(PERCENTILE_CONT(0.5) WITHIN GROUP (ORDER BY ev.latency_ms), 0)::int AS median_latency_ms,
    COUNT(*) FILTER (
      WHERE ev.mastery_after IS NOT NULL AND ev.mastery_before IS NOT NULL
        AND width_bucket(ev.mastery_after, ARRAY[0.6, 0.75, 0.9]::float8[])
          > width_bucket(ev.mastery_before, ARRAY[0.6, 0.75, 0.9]::float8[])
    )::int AS moves_up,
    COUNT(*) FILTER (
      WHERE ev.mastery_after IS NOT NULL AND ev.mastery_before IS NOT NULL
        AND width_bucket(ev.mastery_after, ARRAY[0.6, 0.75, 0.9]::float8[])
          < width_bucket(ev.mastery_before, ARRAY[0.6, 0.75, 0.9]::float8[])
    )::int AS moves_down
  FROM practice_session_items psi
  JOIN practice_sessions ps2 ON ps2.id = psi.session_id
  JOIN ev ON ev.review_card_id = psi.review_card_id
    AND ev.created_at >= ps2.created_at
    AND ev.created_at <= COALESCE(ps2.completed_at, NOW())
  GROUP BY psi.session_id
)
SELECT
  ps.id, ps.created_at, ps.completed_at, ps.total_items, ps.anchor_title, ps.anchor_text_id,
  COALESCE(a.accuracy, 0)::float8 AS accuracy,
  COALESCE(a.median_latency_ms, 0)::int AS median_latency_ms,
  COALESCE(a.moves_up, 0)::int AS moves_up,
  COALESCE(a.moves_down, 0)::int AS moves_down
FROM practice_sessions ps
LEFT JOIN agg a ON a.session_id = ps.id
WHERE ps.user_id = @user_id AND ps.language = @language
ORDER BY
  CASE WHEN @sort::text = 'oldest' THEN ps.created_at END ASC,
  CASE WHEN @sort::text = 'most_moved'
       THEN COALESCE(a.moves_up, 0) + COALESCE(a.moves_down, 0) END DESC,
  ps.created_at DESC, ps.id DESC
LIMIT @lim OFFSET @off;

-- name: GetPracticeSetArcItems :many
-- Section-tagged items for the historical arc glyph, for a batch of sessions.
SELECT
  psi.session_id,
  psi.position,
  psi.section,
  (psi.completed_at IS NOT NULL)::bool AS completed,
  COALESCE(ee.outcome, -1)::float8 AS outcome
FROM practice_session_items psi
LEFT JOIN LATERAL (
  SELECT e.outcome
  FROM evidence_events e
  WHERE e.review_card_id = psi.review_card_id
  ORDER BY e.created_at DESC
  LIMIT 1
) ee ON TRUE
WHERE psi.session_id = ANY(@session_ids::uuid[])
ORDER BY psi.session_id, psi.position;

-- name: GetPracticeRhythm :many
-- One row per calendar day (request timezone) that had at least one set.
-- The handler fills empty days so gaps read as gaps.
SELECT
  to_char((ps.created_at AT TIME ZONE sqlc.arg(timezone)::text)::date, 'YYYY-MM-DD') AS day,
  COUNT(*)::int AS set_count,
  COALESCE(SUM(ps.total_items), 0)::int AS word_count
FROM practice_sessions ps
WHERE ps.user_id = sqlc.arg(user_id)
  AND ps.language = sqlc.arg(language)
  AND (ps.created_at AT TIME ZONE sqlc.arg(timezone)::text)::date
      >= (NOW() AT TIME ZONE sqlc.arg(timezone)::text)::date - (sqlc.arg(days)::int - 1)
GROUP BY 1
ORDER BY 1;

-- name: GetVideoExcerptRhythm :many
-- Completed video excerpt sets per calendar day (request timezone), for the
-- hub's excerpt-counted week run. Same window semantics as GetPracticeRhythm.
SELECT
  to_char((s.completed_at AT TIME ZONE sqlc.arg(timezone)::text)::date, 'YYYY-MM-DD') AS day,
  COUNT(*)::int AS excerpt_count
FROM video_practice_sets s
WHERE s.user_id = sqlc.arg(user_id)
  AND s.language = sqlc.arg(language)
  AND s.status = 'completed'
  AND s.completed_at IS NOT NULL
  AND (s.completed_at AT TIME ZONE sqlc.arg(timezone)::text)::date
      >= (NOW() AT TIME ZONE sqlc.arg(timezone)::text)::date - (sqlc.arg(days)::int - 1)
GROUP BY 1
ORDER BY 1;

-- name: GetPracticeTierFlow :many
-- Tier crossings over the last @days, from consecutive scheduled-review
-- mastery_after values. from bucket -1 = the word's first scheduled review
-- (was "new").
WITH word_ev AS (
  SELECT ee.user_word_id, ee.created_at, ee.mastery_after,
    LAG(ee.mastery_after) OVER (PARTITION BY ee.user_word_id ORDER BY ee.created_at, ee.id) AS mastery_before,
    LAG(ee.id) OVER (PARTITION BY ee.user_word_id ORDER BY ee.created_at, ee.id) AS prev_id
  FROM evidence_events ee
  JOIN user_words uw ON uw.id = ee.user_word_id
  WHERE uw.user_id = @user_id AND uw.language = @language
    AND ee.source = 'scheduled_review' AND ee.mastery_after IS NOT NULL
)
SELECT
  (CASE WHEN prev_id IS NULL THEN -1
       ELSE width_bucket(COALESCE(mastery_before, 0), ARRAY[0.6, 0.75, 0.9]::float8[]) END)::int AS from_bucket,
  width_bucket(mastery_after, ARRAY[0.6, 0.75, 0.9]::float8[])::int AS to_bucket,
  COUNT(*)::int AS transition_count
FROM word_ev
WHERE created_at >= NOW() - make_interval(days => @days::int)
GROUP BY 1, 2
ORDER BY 1, 2;

-- name: GetSessionWordEvents :many
-- Every scheduled-review evidence row for the words in one session, so the
-- handler can derive the "since your last set" discoveries. Ordered by word
-- then time; prev_at / prev_prev_at expose the two most recent gaps.
SELECT
  uw.id AS user_word_id,
  uw.lemma,
  uw.status,
  ee.created_at,
  ee.outcome,
  ee.mastery_after,
  COALESCE(LAG(ee.mastery_after) OVER w, 0)::float8 AS mastery_before,
  (LAG(ee.created_at) OVER w)::timestamptz AS prev_at,
  (LAG(ee.created_at, 2) OVER w)::timestamptz AS prev_prev_at
FROM practice_sessions ps
JOIN practice_session_items psi ON psi.session_id = ps.id
JOIN review_cards rc ON rc.id = psi.review_card_id
JOIN user_words uw ON uw.id = rc.user_word_id
JOIN evidence_events ee ON ee.user_word_id = uw.id AND ee.source = 'scheduled_review'
WHERE ps.id = @session_id::uuid
WINDOW w AS (PARTITION BY uw.id ORDER BY ee.created_at, ee.id)
ORDER BY uw.id, ee.created_at, ee.id;

-- name: GetPracticeTodayPromotions :many
-- Words that crossed up a mastery tier today (request timezone), from the
-- same consecutive-mastery-transition shape as GetPracticeTierFlow, but
-- returning individual word rows instead of aggregate bucket counts.
WITH word_ev AS (
  SELECT ee.user_word_id, ee.created_at, ee.mastery_after,
    LAG(ee.mastery_after) OVER (PARTITION BY ee.user_word_id ORDER BY ee.created_at, ee.id) AS mastery_before,
    LAG(ee.id) OVER (PARTITION BY ee.user_word_id ORDER BY ee.created_at, ee.id) AS prev_id
  FROM evidence_events ee
  JOIN user_words uw ON uw.id = ee.user_word_id
  WHERE uw.user_id = sqlc.arg(user_id) AND uw.language = sqlc.arg(language)
    AND ee.source = 'scheduled_review' AND ee.mastery_after IS NOT NULL
),
promoted AS (
  SELECT user_word_id, created_at, mastery_after
  FROM word_ev
  WHERE (created_at AT TIME ZONE sqlc.arg(timezone)::text)::date
      = (NOW() AT TIME ZONE sqlc.arg(timezone)::text)::date
    AND width_bucket(mastery_after, ARRAY[0.6, 0.75, 0.9]::float8[])
      > (CASE WHEN prev_id IS NULL THEN -1
             ELSE width_bucket(COALESCE(mastery_before, 0), ARRAY[0.6, 0.75, 0.9]::float8[]) END)
)
SELECT DISTINCT ON (p.user_word_id)
  uw.id AS user_word_id,
  uw.lemma,
  COALESCE(src.text_id, '00000000-0000-0000-0000-000000000000'::uuid) AS text_id,
  width_bucket(p.mastery_after, ARRAY[0.6, 0.75, 0.9]::float8[])::int AS to_bucket,
  p.created_at
FROM promoted p
JOIN user_words uw ON uw.id = p.user_word_id
LEFT JOIN LATERAL (
  SELECT wc.text_id
  FROM word_contexts wc
  WHERE wc.user_word_id = uw.id
  ORDER BY wc.created_at DESC
  LIMIT 1
) src ON TRUE
ORDER BY p.user_word_id, p.created_at DESC;

-- name: GetPracticeStrugglingWords :many
-- Words with >=2 misses within their last 5 scheduled-review attempts.
WITH recent AS (
  SELECT
    ee.user_word_id, ee.created_at, ee.outcome,
    ROW_NUMBER() OVER (PARTITION BY ee.user_word_id ORDER BY ee.created_at DESC, ee.id DESC) AS rn
  FROM evidence_events ee
  JOIN user_words uw ON uw.id = ee.user_word_id
  WHERE uw.user_id = @user_id AND uw.language = @language AND ee.source = 'scheduled_review'
),
last5 AS (
  SELECT user_word_id,
    COUNT(*) FILTER (WHERE outcome < 1.0)::int AS misses,
    ARRAY_AGG(outcome >= 1.0 ORDER BY created_at ASC)::bool[] AS attempts
  FROM recent
  WHERE rn <= 5
  GROUP BY user_word_id
  HAVING COUNT(*) FILTER (WHERE outcome < 1.0) >= 2
)
SELECT
  uw.id AS user_word_id,
  uw.lemma,
  COALESCE(src.text_id, '00000000-0000-0000-0000-000000000000'::uuid) AS text_id,
  l.misses,
  l.attempts AS recent_attempts
FROM last5 l
JOIN user_words uw ON uw.id = l.user_word_id
LEFT JOIN LATERAL (
  SELECT wc.text_id
  FROM word_contexts wc
  WHERE wc.user_word_id = uw.id
  ORDER BY wc.created_at DESC
  LIMIT 1
) src ON TRUE
ORDER BY l.misses DESC, uw.lemma ASC
LIMIT 20;

-- name: GetPracticePassages :many
-- Passages that have fed the learner's sets (via practice_session_passages),
-- newest-touched first. known_share_before is the snapshot from the most
-- recent set that touched the passage; known_share_now is computed by the
-- handler from GetTextKnownShares.
WITH touched AS (
  SELECT
    psp.text_id,
    COUNT(DISTINCT psp.session_id)::int AS sets_touched,
    (ARRAY_AGG(psp.known_share_before ORDER BY psp.created_at DESC))[1]::float8 AS known_share_before,
    MAX(psp.created_at) AS last_touched_at
  FROM practice_session_passages psp
  JOIN practice_sessions ps ON ps.id = psp.session_id
  WHERE ps.user_id = @user_id AND ps.language = @language
  GROUP BY psp.text_id
)
SELECT
  t.id AS text_id,
  t.thread_id,
  COALESCE(th.title, '')::text AS title,
  touched.sets_touched,
  touched.known_share_before,
  COUNT(DISTINCT uw.id)::int AS words_saved,
  COUNT(DISTINCT uw.id) FILTER (
    WHERE rc.phase = 'new'
      OR (rc.phase IN ('inferred', 'active') AND rc.next_review_at <= NOW())
  )::int AS words_due
FROM touched
JOIN texts t ON t.id = touched.text_id
JOIN threads th ON th.id = t.thread_id
LEFT JOIN word_contexts wc
  ON wc.text_id = t.id AND wc.user_id = @user_id AND wc.user_word_id IS NOT NULL
LEFT JOIN user_words uw ON uw.id = wc.user_word_id
LEFT JOIN review_cards rc ON rc.user_word_id = uw.id
GROUP BY t.id, t.thread_id, th.title, touched.sets_touched,
  touched.known_share_before, touched.last_touched_at
ORDER BY touched.last_touched_at DESC
LIMIT 12;

-- name: ListVideoSetRangesForText :many
-- Ranges the learner already has (or had completed) sets on, with the excerpt
-- data a set snapshotted; pinned into the excerpt plan so practised excerpts
-- survive planning even if they would no longer be chosen. One row per range,
-- from its newest set.
SELECT DISTINCT ON (token_start, token_end)
  token_start, token_end, start_millis, end_millis, excerpt, translation, created_at
FROM video_practice_sets
WHERE user_id = $1 AND text_id = $2 AND status <> 'abandoned'
ORDER BY token_start, token_end, created_at DESC;
