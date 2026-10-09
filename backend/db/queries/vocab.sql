-- name: UpsertUserWord :one
-- Identity is the lexeme. lexeme_sense_id supplies the stable primary prompt
-- sense when one exists. The occurrence's actual sense is stored separately
-- on word_contexts. A dictionary-less lexeme is still a valid saved word; it
-- starts with an empty translation until LLM sense enrichment supplies one.
INSERT INTO user_words (user_id, lexeme_id, lexeme_sense_id, language, target_language, lemma, pos, translation)
SELECT $1, l.id, s.id, l.language, sqlc.arg(target_language)::text, l.lemma, l.pos, COALESCE(s.translation, '')
FROM lexemes l
LEFT JOIN lexeme_senses s ON s.lexeme_id = l.id
  AND s.target_language = sqlc.arg(target_language)::text
  AND s.id = COALESCE(
  -- A provisional rank-one sense is the stable generic prompt for a
  -- dictionary gap, even when the occurrence being saved resolved to a
  -- different candidate. The occurrence itself is retained on word_contexts.
  (SELECT primary_provisional.id FROM lexeme_senses primary_provisional
   WHERE primary_provisional.lexeme_id = l.id
     AND primary_provisional.target_language = sqlc.arg(target_language)::text
     AND primary_provisional.source = 'llm'
     AND primary_provisional.status = 'provisional'
     AND primary_provisional.sense_rank = 1),
  (SELECT met.id FROM lexeme_senses met
   WHERE met.id = sqlc.narg(lexeme_sense_id)::uuid AND met.lexeme_id = l.id
     AND met.target_language = sqlc.arg(target_language)::text),
  (SELECT def.id FROM lexeme_senses def
   WHERE def.lexeme_id = l.id
     AND def.target_language = sqlc.arg(target_language)::text
     AND def.source = 'dictionary'
     AND def.status = 'canonical'
   ORDER BY def.sense_rank LIMIT 1)
)
WHERE l.id = sqlc.arg(lexeme_id)::uuid
-- Meeting a saved word again in a different sense records a context; it must
-- never rewrite the headline gloss the learner already associates with it.
-- The no-op SET exists only so RETURNING yields the existing row.
ON CONFLICT (user_id, lexeme_id, target_language) DO UPDATE SET
  lexeme_id = user_words.lexeme_id
RETURNING *;

-- name: InsertWordContext :exec
-- The sense is the OCCURRENCE's, passed in by the caller -- not user_words'.
-- These rows are what "senses you have context for" is computed from, so
-- copying the vocabulary row's introducing sense here would make every
-- context claim the same meaning regardless of what was actually read.
INSERT INTO word_contexts (
  user_id, lexeme_id, lexeme_sense_id, user_word_id,
  text_id, start_offset, end_offset, token_position, snippet, pos, translation, alt_translations
)
SELECT us.user_id, us.lexeme_id, sqlc.narg(lexeme_sense_id)::uuid, us.id,
       $2, $3, $4, $5, $6, $7, $8, $9
FROM user_words us
WHERE us.id = $1
ON CONFLICT (user_word_id, text_id, token_position) DO NOTHING;

-- name: TrimWordContexts :exec
-- Caps the context pool per word so passive/backfill capture doesn't grow
-- unbounded -- keeps the newest N, drops the rest.
DELETE FROM word_contexts wc
WHERE wc.user_word_id = $1 AND wc.id NOT IN (
  SELECT inner_wc.id FROM word_contexts inner_wc
  WHERE inner_wc.user_word_id = $1
  ORDER BY inner_wc.created_at DESC
  LIMIT $2
);

-- name: HasWordContext :one
-- Recall requires a sentence to blank. Probe-seeded words can have a
-- dictionary definition before they have appeared in any of the learner's
-- texts, so scheduling must check this separately from translation presence.
SELECT EXISTS(
  SELECT 1
  FROM word_contexts
  WHERE user_word_id = $1
) AS has_context;

-- name: FindOtherSenseOccurrences :many
-- Save-time backfill is sense-scoped, not lemma-scoped: a noun homograph or
-- a different verb meaning must never become recall context for this card.
SELECT tt.* FROM text_tokens tt
JOIN texts t ON t.id = tt.text_id
WHERE t.user_id = $1 AND t.language = $2
  AND tt.lexeme_sense_id = $3 AND tt.text_id != $4
ORDER BY t.created_at DESC
LIMIT $5;

-- name: FindOtherLexemeOccurrencesBulk :many
-- Bulk sibling of FindOtherSenseOccurrences for probe-seeded words: scoped
-- by lexeme (a probe-seeded word has no occurrence to pin a sense to, unlike
-- a manual save) and by a whole array of newly-seeded lexemes at once,
-- capped per-lexeme via ROW_NUMBER so this is one indexed pass over the
-- user's tokens rather than one query per word.
SELECT tt.* FROM (
  SELECT tt.*,
         ROW_NUMBER() OVER (PARTITION BY tt.lexeme_id ORDER BY t.created_at DESC) AS rn
  FROM text_tokens tt
  JOIN texts t ON t.id = tt.text_id
  WHERE t.user_id = sqlc.arg(user_id)::uuid
    AND t.language = sqlc.arg(language)::text
    AND tt.lexeme_id = ANY(sqlc.arg(lexeme_ids)::uuid[])
) tt
WHERE tt.rn <= sqlc.arg(per_lexeme_limit)::int;

-- name: InsertWordContexts :execrows
-- Bulk sibling of InsertWordContext for probe-seeded backfill. JSONB rather
-- than parallel unnest arrays for the same reason as
-- BulkUpdateTokenTranslations: alt_translations is itself TEXT[], and
-- unnest() over a TEXT[][] flattens it, losing the per-row grouping. Each
-- element is {"user_word_id": uuid, "text_id": uuid, "start_offset": int,
-- "end_offset": int, "token_position": int, "snippet": text, "pos": text,
-- "translation": text, "alts": [text], "lexeme_sense_id": uuid-or-empty}.
-- lexeme_id/user_id are pulled from user_words, not carried per-element,
-- since every context here is for a specific already-known saved word.
INSERT INTO word_contexts (
  user_id, lexeme_id, lexeme_sense_id, user_word_id,
  text_id, start_offset, end_offset, token_position, snippet, pos, translation, alt_translations
)
SELECT us.user_id, us.lexeme_id, v.lexeme_sense_id, v.user_word_id,
       v.text_id, v.start_offset, v.end_offset, v.token_position, v.snippet, v.pos, v.translation, v.alt_translations
FROM (
  SELECT (e->>'user_word_id')::uuid AS user_word_id,
         (e->>'text_id')::uuid AS text_id,
         (e->>'start_offset')::int AS start_offset,
         (e->>'end_offset')::int AS end_offset,
         (e->>'token_position')::int AS token_position,
         e->>'snippet' AS snippet,
         e->>'pos' AS pos,
         e->>'translation' AS translation,
         ARRAY(SELECT jsonb_array_elements_text(e->'alts')) AS alt_translations,
         NULLIF(e->>'lexeme_sense_id', '')::uuid AS lexeme_sense_id
  FROM jsonb_array_elements(sqlc.arg(contexts)::jsonb) AS e
) v
JOIN user_words us ON us.id = v.user_word_id
ON CONFLICT (user_word_id, text_id, token_position) DO NOTHING;

-- name: DeleteUserWordByLexeme :execrows
DELETE FROM user_words
WHERE user_id = $1 AND lexeme_id = $2 AND target_language = $3;

-- name: ResetUserWordProgress :one
-- Back to a freshly saved word. The four statements that follow clear what
-- the cached columns were derived from; callers run all of them in one
-- transaction.
UPDATE user_words
SET status = 'new', mastery_score = 0, next_review_at = NULL, next_review_mode = 'recognition'
WHERE id = $1 AND user_id = $2
RETURNING *;

-- name: DeleteWordMasteryForWord :exec
DELETE FROM word_mastery WHERE user_word_id = $1;

-- name: DeleteEvidenceEventsForWord :exec
-- The log is append-only except here: recompute_mastery replays it, so a
-- reset that kept the events would be undone by the next recompute.
DELETE FROM evidence_events WHERE user_word_id = $1;

-- name: ResetReviewCardsForWord :exec
UPDATE review_cards
SET phase = 'new', next_review_at = NULL, stability = 0, difficulty = 0, fsrs_state = 0,
    reps = 0, lapses = 0, scheduled_days = 0, last_reviewed_at = NULL,
    next_review_mode = 'recognition', updated_at = NOW()
WHERE user_word_id = $1;

-- name: GetUserWordsByLexemeIDs :many
SELECT * FROM user_words
WHERE user_id = $1 AND lexeme_id = ANY(@lexeme_ids::uuid[]);

-- name: GetUserWordsByIDs :many
SELECT * FROM user_words
WHERE user_id = $1 AND id = ANY(@ids::uuid[]);

-- name: ListAssessmentEstimateWordIDs :many
-- A probe-created word remains an assessment estimate until the learner has
-- supplied at least one scheduled-review response. This deliberately tracks
-- evidence provenance separately from the shared mastery tier.
SELECT uw.id
FROM user_words uw
WHERE uw.user_id = $1
  AND uw.language = $2
  AND uw.id = ANY(@ids::uuid[])
  AND EXISTS (
    SELECT 1 FROM user_word_sources uws
    WHERE uws.user_word_id = uw.id AND uws.source = 'probe'
  )
  AND NOT EXISTS (
    SELECT 1 FROM evidence_events ee
    WHERE ee.user_word_id = uw.id AND ee.source = 'scheduled_review'
  );

-- name: ListAnkiEstimateWordIDs :many
-- Imported scheduling is useful prior evidence, but remains explicitly
-- provisional until this app observes one scheduled-review response.
SELECT uw.id
FROM user_words uw
WHERE uw.user_id = $1
  AND uw.language = $2
  AND uw.id = ANY(@ids::uuid[])
  AND EXISTS (
    SELECT 1 FROM user_word_sources uws
    WHERE uws.user_word_id = uw.id AND uws.source = 'anki'
  )
  AND NOT EXISTS (
    SELECT 1 FROM evidence_events ee
    WHERE ee.user_word_id = uw.id AND ee.source = 'scheduled_review'
  );

-- name: GetLemmaFrequency :one
SELECT frequency, rank FROM lemma_frequencies
WHERE language = $1 AND lemma = $2;

-- name: GetLexemeFrequency :one
-- Per-lexeme frequency for callers that already know the pos. Absolute
-- frequency is the lemma total times that pos's corpus share, and rank is
-- over that product -- see lexeme_frequencies. Falls back to the lemma's own
-- figures when the corpus sample has no split (rare lemmas, and every lemma
-- past roughly rank 10000), so a caller always gets a usable number rather
-- than a zero it has to special-case.
SELECT
  COALESCE(lxf.pos_share * lf.frequency, lf.frequency)::float8 AS frequency,
  COALESCE(lxf.rank, lf.rank)::int AS rank
FROM lemma_frequencies lf
LEFT JOIN lexeme_frequencies lxf
  ON lxf.language = lf.language AND lxf.lemma = lf.lemma AND lxf.pos = $3
WHERE lf.language = $1 AND lf.lemma = $2;

-- name: GetTextToken :one
SELECT * FROM text_tokens
WHERE text_id = $1 AND position = $2;

-- Dashboard word-list queries (see internal/api/vocab.go's ListUserWords),
-- one per WordSort mode rather than a single dynamic ORDER BY -- each
-- sort needs its own keyset predicate over a different column, and
-- next_review_at additionally needs NULLS LAST handling (a never-reviewed
-- word has none yet). search/statuses are shared filters across all four:
-- pass '' / an empty slice respectively when unfiltered.

-- name: ListUserWordsByRecency :many
SELECT * FROM user_words
WHERE
  user_id = @user_id
  AND language = @language
  AND (@search::text = '' OR lemma ILIKE '%' || @search::text || '%')
  AND (cardinality(@statuses::text[]) = 0 OR status = ANY(@statuses::text[]))
  AND (
    sqlc.narg('cursor_time')::timestamptz IS NULL
    OR (created_at, id) < (sqlc.narg('cursor_time')::timestamptz, sqlc.narg('cursor_id')::uuid)
  )
ORDER BY created_at DESC, id DESC
LIMIT @page_size;

-- name: ListUserWordsByMasteryAsc :many
-- Weakest-first -- surfaces words most in need of attention.
SELECT * FROM user_words
WHERE
  user_id = @user_id
  AND language = @language
  AND (@search::text = '' OR lemma ILIKE '%' || @search::text || '%')
  AND (cardinality(@statuses::text[]) = 0 OR status = ANY(@statuses::text[]))
  AND (
    sqlc.narg('cursor_mastery')::float8 IS NULL
    OR (mastery_score, id) > (sqlc.narg('cursor_mastery')::float8, sqlc.narg('cursor_id')::uuid)
  )
ORDER BY mastery_score ASC, id ASC
LIMIT @page_size;

-- name: ListUserWordsByMasteryDesc :many
-- Strongest-first.
SELECT * FROM user_words
WHERE
  user_id = @user_id
  AND language = @language
  AND (@search::text = '' OR lemma ILIKE '%' || @search::text || '%')
  AND (cardinality(@statuses::text[]) = 0 OR status = ANY(@statuses::text[]))
  AND (
    sqlc.narg('cursor_mastery')::float8 IS NULL
    OR (mastery_score, id) < (sqlc.narg('cursor_mastery')::float8, sqlc.narg('cursor_id')::uuid)
  )
ORDER BY mastery_score DESC, id DESC
LIMIT @page_size;

-- name: ListUserWordsByNextReview :many
-- Soonest-due-first; never-reviewed words (next_review_at IS NULL) sort
-- last. has_cursor distinguishes "first page" from "the cursor row's own
-- next_review_at was NULL" -- cursor_next_review being NULL can't carry
-- that distinction by itself, since NULL is also what an absent cursor
-- looks like.
SELECT * FROM user_words
WHERE
  user_id = @user_id
  AND language = @language
  AND (@search::text = '' OR lemma ILIKE '%' || @search::text || '%')
  AND (cardinality(@statuses::text[]) = 0 OR status = ANY(@statuses::text[]))
  AND (
    NOT @has_cursor::bool
    OR (
      sqlc.narg('cursor_next_review')::timestamptz IS NULL
      AND next_review_at IS NULL
      AND id > sqlc.narg('cursor_id')::uuid
    )
    OR (
      sqlc.narg('cursor_next_review')::timestamptz IS NOT NULL
      AND (
        next_review_at IS NULL
        OR (next_review_at, id) > (sqlc.narg('cursor_next_review')::timestamptz, sqlc.narg('cursor_id')::uuid)
      )
    )
  )
ORDER BY next_review_at ASC NULLS LAST, id ASC
LIMIT @page_size;

-- name: ListUserWordsByLastEvidence :many
-- Most-recently-practised first: ordered by the newest mastery evidence on
-- any of the word's skills. Words never practised sort last. The cursor is
-- just the previous page's last word id -- its timestamp is looked up here,
-- so the client needs no extra field to page.
SELECT uw.* FROM user_words uw
LEFT JOIN LATERAL (
  SELECT max(wm.last_evidence_at) AS ts FROM word_mastery wm WHERE wm.user_word_id = uw.id
) le ON true
WHERE
  uw.user_id = @user_id
  AND uw.language = @language
  AND (@search::text = '' OR uw.lemma ILIKE '%' || @search::text || '%')
  AND (cardinality(@statuses::text[]) = 0 OR uw.status = ANY(@statuses::text[]))
  AND (
    NOT @has_cursor::bool
    OR (COALESCE(le.ts, '-infinity'::timestamptz), uw.id) < (
      SELECT COALESCE(max(wm.last_evidence_at), '-infinity'::timestamptz), @cursor_id::uuid
      FROM word_mastery wm WHERE wm.user_word_id = @cursor_id::uuid
    )
  )
ORDER BY COALESCE(le.ts, '-infinity'::timestamptz) DESC, uw.id DESC
LIMIT @page_size;

-- name: CountUserWordsByStatus :many
-- Feeds GetVocabStats' status_counts map.
SELECT status, count(*)::int AS count
FROM user_words
WHERE user_id = $1 AND language = $2
GROUP BY status;

-- name: SumUserWordsMastery :one
-- Feeds GetVocabStats' effective_known_words (the dashboard progress
-- bar's fill: a continuous sum rather than a raw "known" count, so
-- partial progress on every saved word shows up immediately instead of
-- only once a word crosses into the top tier).
SELECT COALESCE(SUM(mastery_score), 0)::float8 AS total
FROM user_words
WHERE user_id = $1 AND language = $2;

-- name: SumUserVideoSeconds :one
-- Feeds GetVocabStats' video_seconds. No duration column exists, so an
-- audio-transcribed video's length is its last diarized turn's end; a
-- caption-only video (no turn timings) is estimated from its transcript's
-- word count at ~150 spoken words per minute.
SELECT COALESCE(SUM(COALESCE(
    (SELECT MAX(tt.end_millis) FROM text_transcript_turns tt WHERE tt.text_id = t.id) / 1000.0,
    array_length(regexp_split_to_array(btrim(t.content), '\s+'), 1) * 60.0 / 150
)), 0)::float8 AS seconds
FROM texts t
WHERE t.user_id = $1
  AND t.language = $2
  AND t.source = 'youtube'
  AND (t.transcript_downloaded_at IS NOT NULL OR t.transcribed_at IS NOT NULL)
  AND btrim(t.content) <> '';

-- name: SumUserPracticeSeconds :one
-- Feeds GetVocabStats' practice_seconds with active time across practice
-- sessions. Session wall-clock is unusable (abandoning a stale session stamps
-- completed_at at abandon time), so count the gap since the previous answer
-- (or session start), capped at 5 minutes so a walked-away tab doesn't count.
WITH practice_items AS (
    SELECT EXTRACT(EPOCH FROM psi.completed_at - COALESCE(
        LAG(psi.completed_at) OVER (PARTITION BY psi.session_id ORDER BY psi.completed_at),
        ps.created_at
    )) AS seconds
    FROM practice_session_items psi
    JOIN practice_sessions ps ON ps.id = psi.session_id
    WHERE ps.user_id = sqlc.arg(user_id) AND ps.language = sqlc.arg(language)
      AND psi.completed_at IS NOT NULL
)
SELECT COALESCE(SUM(LEAST(GREATEST(seconds, 0), 300)), 0)::float8 AS seconds
FROM practice_items;

-- name: ListEffectiveVocabHistory :many
-- Rebuild the historical form of SumUserWordsMastery from the append-only
-- evidence log. Probe-seeded words begin at their recorded prior; all other
-- words begin at zero. Each evidence event then contributes only its delta,
-- making the running total the same mastery-weighted vocabulary unit the
-- dashboard shows today.
WITH word_bases AS (
  SELECT
    uw.id AS user_word_id,
    (uw.created_at AT TIME ZONE 'UTC')::date AS day,
    CASE WHEN uws.user_word_id IS NULL THEN 0::float8
         ELSE COALESCE(wm.provisional_probability, 0)::float8
    END AS base_score
  FROM user_words uw
  LEFT JOIN user_word_sources uws
    ON uws.user_word_id = uw.id AND uws.source = 'probe'
  LEFT JOIN word_mastery wm
    ON wm.user_word_id = uw.id
   AND wm.skill = 'meaning_recognition'
   AND wm.target_form = ''
  WHERE uw.user_id = $1 AND uw.language = $2
), event_scores AS (
  SELECT
    ee.user_word_id,
    (ee.created_at AT TIME ZONE 'UTC')::date AS day,
    ee.mastery_after,
    LAG(ee.mastery_after) OVER (PARTITION BY ee.user_word_id ORDER BY ee.created_at, ee.id) AS previous_score
  FROM evidence_events ee
  JOIN word_bases wb ON wb.user_word_id = ee.user_word_id
  WHERE ee.mastery_after IS NOT NULL
), daily_changes AS (
  SELECT day, base_score AS delta
  FROM word_bases
  WHERE base_score <> 0

  UNION ALL

  SELECT es.day, es.mastery_after - COALESCE(es.previous_score, wb.base_score) AS delta
  FROM event_scores es
  JOIN word_bases wb ON wb.user_word_id = es.user_word_id
), changes_by_day AS (
  SELECT day, SUM(delta)::float8 AS delta
  FROM daily_changes
  GROUP BY day
)
SELECT day, SUM(delta) OVER (ORDER BY day)::float8 AS effective_known_words
FROM changes_by_day
ORDER BY day ASC;

-- name: GetLatestWordContexts :many
-- One most-recent context per user_word, batched for populating
-- UserWord.translation/alt_translations across a dashboard page in a
-- single query. Words saved via the vocab probe's bulk seeding have no
-- word_contexts row at all (SeedProvisionalKnownWords only writes
-- user_words) -- callers fall back to GetPrimaryLemmaSenses (see
-- frequencies.sql) for those.
SELECT DISTINCT ON (user_word_id) *
FROM word_contexts
WHERE user_word_id = ANY(@user_word_ids::uuid[])
ORDER BY user_word_id, created_at DESC;

-- name: GetRandomWordContexts :many
-- One random context per user_word, batched for rendering a page of review
-- cards in a single query -- randomized so recall doesn't always draw the
-- same sentence for a word with many captured occurrences. Prefer a context
-- with a usable translation so a recognition card does not silently fall
-- back just because the random context was captured before translation ran.
SELECT DISTINCT ON (user_word_id) *
FROM word_contexts
WHERE user_word_id = ANY(@user_word_ids::uuid[])
ORDER BY user_word_id, (btrim(translation) = '' OR translation = '…'), random();

-- A recognition card needs three wrong meanings. The old implementation
-- sourced them only from the current due/new batch, so a user with fewer
-- than four cards -- or a small due batch -- could never receive recognition
-- even when the mode lottery selected it. Keep a modest dictionary-backed
-- pool available as well; BuildOptions still prefers same-POS, frequency-
-- matched candidates and removes duplicate meanings. frequency_rank is
-- per-lexeme where the corpus sample has a split, so "frequency-matched"
-- compares the noun reading of a homograph against other nouns of similar
-- frequency rather than against its lemma's combined total.
-- name: GetRecognitionCandidates :many
SELECT
  l.lemma,
  l.pos,
  ls.translation,
  COALESCE(lxf.rank, lf.rank, 0)::int AS frequency_rank
FROM lexeme_senses ls
JOIN lexemes l ON l.id = ls.lexeme_id
LEFT JOIN lemma_frequencies lf
  ON lf.language = l.language AND lf.lemma = l.lemma
LEFT JOIN lexeme_frequencies lxf
  ON lxf.language = l.language AND lxf.lemma = l.lemma AND lxf.pos = l.pos
WHERE l.language = $1
  AND ls.sense_rank = 1
  AND ls.source = 'dictionary'
  AND ls.status = 'canonical'
  AND btrim(ls.translation) <> ''
ORDER BY random()
LIMIT $2;

-- name: BackfillWordContextTranslations :exec
-- Fills in translation/alt_translations on word_contexts rows that were
-- saved before their text's translate job finished (translation was still
-- "" at save time). Matched by (text_id, token_position) against the
-- now-translated text_tokens for the same text -- word_contexts' own
-- start/end offsets are relative to the extracted snippet, not the text's
-- content, so they can't be joined against text_tokens' content-relative
-- offsets directly.
UPDATE word_contexts wc
SET translation = tt.translation,
    alt_translations = tt.alt_translations,
    lexeme_sense_id = tt.lexeme_sense_id
FROM text_tokens tt
WHERE wc.text_id = $1
  AND (btrim(wc.translation) = '' OR wc.translation = '…')
  AND tt.text_id = wc.text_id
  AND tt.position = wc.token_position
  AND (tt.translation != '' OR tt.lexeme_sense_id IS NOT NULL);

-- Fills in the stable primary review/display translation on words saved from
-- a dictionary gap before the sense-enrichment pass finished. Contexts keep
-- their occurrence-specific sense; the saved word uses provisional rank one
-- when the LLM supplied one, otherwise the canonical dictionary rank one.
-- name: BackfillUserWordPrimaryTranslations :exec
UPDATE user_words uw
SET lexeme_sense_id = primary_sense.id,
    translation = primary_sense.translation
FROM word_contexts wc
JOIN LATERAL (
  SELECT s.id, s.translation
  FROM lexeme_senses s
  WHERE s.lexeme_id = wc.lexeme_id
    AND (
      (s.source = 'llm' AND s.status = 'provisional' AND s.sense_rank = 1)
      OR (s.source = 'dictionary' AND s.status = 'canonical')
    )
  ORDER BY (s.source = 'llm' AND s.status = 'provisional' AND s.sense_rank = 1) DESC,
           s.sense_rank
  LIMIT 1
) primary_sense ON true
WHERE wc.text_id = $1
  AND wc.user_word_id = uw.id
  AND btrim(uw.translation) = '';

-- Same shape as BackfillUserWordPrimaryTranslations, but not scoped through
-- word_contexts -- a probe-seeded user_words row has no text occurrence to
-- backfill from, only a lexeme_id. Deliberately unscoped by user_id: a
-- lexeme's senses are shared, global state, so once one gets generated,
-- every user whose user_words row references it -- not just whoever's
-- probe/text triggered generation -- should have its blank translation
-- filled in.
-- name: BackfillUserWordPrimaryTranslationsByLexeme :execrows
--
-- The FROM-list subquery here cannot reference uw.lexeme_id the way
-- BackfillUserWordPrimaryTranslations' LATERAL join references wc.lexeme_id
-- -- LATERAL lets a FROM-list item see an *earlier* FROM-list item, but the
-- UPDATE target (uw) is never itself a FROM-list item, so nothing can be
-- lateral to it. DISTINCT ON picks one best sense per lexeme_id in a
-- self-contained subquery instead, and the correlation to uw happens only in
-- the outer WHERE, same as any ordinary UPDATE ... FROM.
UPDATE user_words uw
SET lexeme_sense_id = ranked.id,
    translation = ranked.translation
FROM (
  SELECT DISTINCT ON (s.lexeme_id) s.lexeme_id, s.id, s.translation
  FROM lexeme_senses s
  WHERE s.lexeme_id = ANY(sqlc.arg(lexeme_ids)::uuid[])
    AND (
      (s.source = 'llm' AND s.status = 'provisional' AND s.sense_rank = 1)
      OR (s.source = 'dictionary' AND s.status = 'canonical')
    )
  ORDER BY s.lexeme_id,
           (s.source = 'llm' AND s.status = 'provisional' AND s.sense_rank = 1) DESC,
           s.sense_rank
) ranked
WHERE uw.lexeme_id = ranked.lexeme_id
  AND btrim(uw.translation) = '';

-- name: GetWordContextByID :one
-- Fetches the exact context a review card was built from (its id is
-- round-tripped through SubmitAnswer) so grading matches what was shown,
-- not whatever GetRandomWordContexts would draw on a second call.
SELECT * FROM word_contexts
WHERE id = $1 AND user_word_id = $2;

-- name: GetUserWord :one
SELECT * FROM user_words
WHERE id = $1 AND user_id = $2;

-- name: GetCanonicalDictionarySensesForLemma :many
-- Typed recognition can accept a different lemma only when the existing
-- offline dictionary provides strong evidence that it answers the displayed
-- gloss. Restrict by language and POS before comparing meanings in Go; this
-- avoids both an LLM call and cross-POS homograph matches.
SELECT l.lemma, s.translation
FROM lexemes l
JOIN lexeme_senses s ON s.lexeme_id = l.id
WHERE l.language = sqlc.arg(language)::text
  AND l.lemma = lower(btrim(sqlc.arg(lemma)::text))
  AND l.pos = sqlc.arg(pos)::text
  AND s.source = 'dictionary'
  AND s.status = 'canonical'
ORDER BY s.sense_rank;

-- name: GetReviewContextTokens :many
-- The target token behind each of a page's word_contexts, for the practice
-- screen's grammar line and for locating the target within its source text.
-- Joined on (text_id, position) rather than on offsets because
-- word_contexts' own start/end are relative to the extracted snippet while
-- text_tokens' are relative to the text's content (same reason
-- BackfillWordContextTranslations joins that way).
SELECT wc.id AS word_context_id, sqlc.embed(tt)
FROM word_contexts wc
JOIN text_tokens tt
  ON tt.text_id = wc.text_id AND tt.position = wc.token_position
WHERE wc.id = ANY(@word_context_ids::uuid[]);

-- name: GetPassageSourcesByIDs :many
-- Content + display title for the texts a page of review cards was drawn
-- from. Kept separate from GetReviewContextTokens so a text's content is
-- transferred once per text rather than once per card -- content can be a
-- whole video transcript. Title falls back to a preview of the content, the
-- same fallback the thread sidebar makes.
SELECT t.id, t.content, COALESCE(th.title, '')::text AS title
FROM texts t
JOIN threads th ON th.id = t.thread_id
WHERE t.id = ANY(@text_ids::uuid[]) AND t.user_id = @user_id;

-- The word page (/vocab/[id], see GetWordDetail in internal/api/vocab.go).
-- Everything below serves one word at a time, in contrast to the batched
-- dashboard queries above -- a page renders exactly one word, so there is no
-- N+1 to amortize here.

-- name: ListWordContextsForWord :many
-- Every place this word was met, newest first, for the word page's contexts
-- block. start_offset/end_offset are rune offsets into `snippet` itself (see
-- the table comment), which is what lets the frontend mark the occurrence
-- without re-tokenizing.
SELECT * FROM word_contexts
WHERE user_word_id = @user_word_id
ORDER BY created_at DESC
LIMIT @row_limit;

-- name: CountWordContexts :one
-- The "Seen in · N" headline, which counts every context rather than only the
-- capped page returned above.
SELECT count(*)::int AS count
FROM word_contexts
WHERE user_word_id = @user_word_id;

-- name: ListReviewEventsForWord :many
-- The word page's complete mastery log and mastery-over-time chart. Newest
-- first to match the log's reading order; the chart reverses it. Do not filter
-- by source or skill: newly added exercise types must appear without a query
-- change.
SELECT * FROM evidence_events
WHERE user_word_id = @user_word_id
ORDER BY created_at DESC
LIMIT @row_limit;

-- name: CountReviewEventsForWord :one
-- Totals for the counts strip, so it stays correct when the log above is
-- capped. This intentionally has the same all-evidence scope as
-- ListReviewEventsForWord.
SELECT
  count(*)::int AS review_count,
  count(*) FILTER (WHERE outcome >= 1.0)::int AS correct_count
FROM evidence_events
WHERE user_word_id = @user_word_id;

-- name: GetTextTitlesByIDs :many
-- Display titles for the texts a word's contexts point at. A lean sibling of
-- GetPassageSourcesByIDs: same title-falls-back-to-content-preview rule as the
-- thread sidebar, but the preview is computed in SQL rather than transferring
-- t.content, which can be a whole video transcript, to render one meta line.
SELECT
  t.id,
  th.id AS thread_id,
  COALESCE(th.title, '')::text AS title,
  left(regexp_replace(t.content, '\s+', ' ', 'g'), 80)::text AS preview
FROM texts t
JOIN threads th ON th.id = t.thread_id
WHERE t.id = ANY(@text_ids::uuid[]) AND t.user_id = @user_id;

-- name: ListLexemeSensesForWord :many
-- Every sense of a saved word's lexeme, with how many contexts the learner
-- has met each one in. Drives the vocab page's sense list: senses with a
-- non-zero count are the ones actually encountered, the rest are the word's
-- unexplored range.
SELECT s.id AS lexeme_sense_id, s.sense_rank, s.translation, s.source, s.status,
       COUNT(wc.id) AS context_count
FROM user_words uw
JOIN lexeme_senses s ON s.lexeme_id = uw.lexeme_id
LEFT JOIN word_contexts wc
  ON wc.user_word_id = uw.id AND wc.lexeme_sense_id = s.id
WHERE uw.id = $1 AND uw.user_id = $2
  AND s.target_language = uw.target_language
  AND s.status <> 'rejected'
GROUP BY s.id, s.sense_rank, s.translation, s.source, s.status
ORDER BY s.sense_rank;
