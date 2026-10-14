-- name: CreateText :one
INSERT INTO texts (user_id, thread_id, content, language, target_language, source, url)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: UpdateTextContent :exec
UPDATE texts SET content = $1 WHERE id = $2;

-- name: MarkTextTranscriptDownloaded :exec
UPDATE texts
SET transcript_downloaded_at = NOW(),
    transcript_source = 'youtube_caption',
    transcript_provider = NULL,
    transcript_model = NULL
WHERE id = $1;

-- name: MarkTextAudioDownloaded :exec
UPDATE texts
SET audio_downloaded_at = NOW(),
    transcript_source = 'audio_stt'
WHERE id = $1;

-- name: MarkTextTranscriptFormatted :exec
UPDATE texts
SET transcript_formatted_at = NOW()
WHERE id = $1;

-- name: StoreDiarizedTranscript :exec
UPDATE texts
SET content = $1,
    transcript_source = 'audio_stt',
    transcript_provider = $2,
    transcript_model = $3,
    transcribed_at = NOW()
WHERE id = $4;

-- name: DeleteTextTranscriptTurns :exec
DELETE FROM text_transcript_turns
WHERE text_id = $1;

-- name: InsertTextTranscriptTurn :exec
INSERT INTO text_transcript_turns (
  text_id, position, speaker, start_millis, end_millis, confidence, content
) VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: GetTextTranscriptTurns :many
SELECT text_id, position, speaker, start_millis, end_millis, confidence, content
FROM text_transcript_turns
WHERE text_id = $1
ORDER BY position ASC;

-- name: CreateAudioAsset :one
INSERT INTO audio_assets (storage_provider, storage_key, content_type, byte_size, sha256)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (storage_key) DO UPDATE SET storage_key = EXCLUDED.storage_key
RETURNING *;

-- name: CreateTextAudioTrack :one
INSERT INTO text_audio_tracks (text_id, audio_asset_id, kind, language)
VALUES ($1, $2, 'original', $3)
ON CONFLICT (text_id, kind) DO UPDATE SET audio_asset_id = EXCLUDED.audio_asset_id
RETURNING *;

-- name: GetTextAudioTrack :one
SELECT tat.*, aa.storage_key, aa.content_type
FROM text_audio_tracks tat
JOIN audio_assets aa ON aa.id = tat.audio_asset_id
WHERE tat.text_id = $1 AND tat.kind = 'original';

-- name: SetTextAudioTrackWaveform :exec
UPDATE text_audio_tracks
SET waveform_peaks = $2, waveform_peak_hz = $3
WHERE id = $1;

-- name: DeleteAudioTranscriptWords :exec
DELETE FROM audio_transcript_words WHERE track_id = $1;

-- name: InsertAudioTranscriptWord :exec
INSERT INTO audio_transcript_words (
  track_id, position, surface, start_millis, end_millis, confidence, speaker
) VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: GetAudioTranscriptWords :many
SELECT * FROM audio_transcript_words WHERE track_id = $1 ORDER BY position ASC;

-- name: DeleteTextTokenAudioTimingsForTrack :exec
DELETE FROM text_token_audio_timings WHERE track_id = $1;

-- name: InsertTextTokenAudioTiming :exec
INSERT INTO text_token_audio_timings (track_id, text_token_id, start_millis, end_millis, confidence)
VALUES ($1, $2, $3, $4, $5);

-- name: GetTextAudioPlayback :one
SELECT aa.storage_key, aa.content_type,
       tat.waveform_peaks, tat.waveform_peak_hz,
       MIN(ttat.start_millis)::int AS start_millis,
       MAX(ttat.end_millis)::int AS end_millis
FROM texts t
JOIN text_audio_tracks tat ON tat.text_id = t.id AND tat.kind = 'original'
JOIN audio_assets aa ON aa.id = tat.audio_asset_id
JOIN text_tokens tt ON tt.text_id = t.id
JOIN text_token_audio_timings ttat ON ttat.track_id = tat.id AND ttat.text_token_id = tt.id
WHERE t.id = $1 AND t.user_id = $2 AND tt.position BETWEEN $3 AND $4
GROUP BY aa.storage_key, aa.content_type, tat.waveform_peaks, tat.waveform_peak_hz;

-- name: GetTextAudioNeighborTimings :one
-- Edges of the words just outside a token range: the latest end among tokens
-- before it and the earliest start among tokens after it (-1 when there is
-- none). Playback uses them to cut inside the silence between words rather
-- than a fixed pad that leaks neighbours in.
SELECT COALESCE(MAX(ttat.end_millis) FILTER (WHERE tt.position < $2), -1)::int AS prev_end_millis,
       COALESCE(MIN(ttat.start_millis) FILTER (WHERE tt.position > $3), -1)::int AS next_start_millis
FROM text_audio_tracks tat
JOIN text_tokens tt ON tt.text_id = tat.text_id
JOIN text_token_audio_timings ttat ON ttat.track_id = tat.id AND ttat.text_token_id = tt.id
WHERE tat.text_id = $1 AND tat.kind = 'original';

-- name: GetTextTokenAudioTimingsInRange :many
-- Per-word native timings for a token-position range. The shadow prosody job
-- uses these to line the learner's delivery up against the native speaker's
-- for the same words.
SELECT tt.position, tt.surface, ttat.start_millis, ttat.end_millis
FROM text_audio_tracks tat
JOIN text_tokens tt ON tt.text_id = tat.text_id
JOIN text_token_audio_timings ttat ON ttat.track_id = tat.id AND ttat.text_token_id = tt.id
WHERE tat.text_id = $1 AND tat.kind = 'original' AND tt.position BETWEEN $2 AND $3
ORDER BY tt.position ASC;

-- name: GetTextTranscriptTiming :many
-- All aligned per-token timings for a text, in absolute source-track
-- milliseconds (no request-window rebasing). Drives transcript/video sync
-- against a video the client is already playing elsewhere, so unlike
-- GetTextAudioPlayback this never touches audio_assets/waveforms and needs
-- no token range.
SELECT tt.position, ttat.start_millis, ttat.end_millis
FROM texts t
JOIN text_audio_tracks tat ON tat.text_id = t.id AND tat.kind = 'original'
JOIN text_tokens tt ON tt.text_id = t.id
JOIN text_token_audio_timings ttat ON ttat.track_id = tat.id AND ttat.text_token_id = tt.id
WHERE t.id = $1 AND t.user_id = $2
ORDER BY tt.position ASC;

-- name: GetText :one
SELECT * FROM texts
WHERE id = $1 AND user_id = $2;

-- name: GetTextByID :one
-- Unscoped lookup for internal worker use, where ownership was already
-- established at submission time and no caller identity is in scope.
SELECT * FROM texts
WHERE id = $1;

-- name: GetTextsByIDs :many
-- Batch text-content loader for the probe context backfill worker:
-- FindOtherLexemeOccurrencesBulk can return matches across many of a user's
-- texts, so this loads each distinct one once instead of looping GetText
-- per match. Unscoped, like GetTextByID -- ownership was already
-- established by that query's own user_id filter.
SELECT * FROM texts
WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: ListTexts :many
SELECT *
FROM texts
WHERE
  user_id = @user_id
  AND source = 'youtube'
  AND (
    sqlc.narg('cursor_time')::timestamptz IS NULL
    OR (created_at, id) < (sqlc.narg('cursor_time')::timestamptz, sqlc.narg('cursor_id')::uuid)
  )
ORDER BY created_at DESC, id DESC
LIMIT @page_size;

-- name: GetTextTokens :many
SELECT *
FROM text_tokens
WHERE text_id = $1
ORDER BY position ASC;

-- name: GetTextSentenceTranslations :many
SELECT *
FROM text_sentence_translations
WHERE text_id = $1
ORDER BY position ASC;

-- name: ReplaceTextSentenceTranslations :exec
WITH deleted AS (
  DELETE FROM text_sentence_translations WHERE text_id = sqlc.arg(text_id)
)
INSERT INTO text_sentence_translations (
  text_id, position, source_start_offset, source_end_offset,
  token_start, token_end, source_text, translation, chunks
)
SELECT
  sqlc.arg(text_id), sentence.position, sentence.source_start_offset, sentence.source_end_offset,
  sentence.token_start, sentence.token_end, sentence.source_text, sentence.translation,
  COALESCE(sentence.chunks, '[]'::jsonb)
FROM jsonb_to_recordset(sqlc.arg(sentences)::jsonb) AS sentence(
  position INTEGER,
  source_start_offset INTEGER,
  source_end_offset INTEGER,
  token_start INTEGER,
  token_end INTEGER,
  source_text TEXT,
  translation TEXT,
  chunks JSONB
);

-- name: GetTextTokensForTexts :many
SELECT *
FROM text_tokens
WHERE text_id = ANY(@text_ids::uuid[])
ORDER BY text_id, position ASC;

-- name: DeleteTextTokens :exec
DELETE FROM text_tokens
WHERE text_id = $1;

-- name: InsertTextToken :exec
INSERT INTO text_tokens (
  text_id, position, surface, lemma, pos, tense, mood, person, number,
  frequency, frequency_rank, translation, alt_translations, lexeme_id, lexeme_sense_id,
  start_offset, end_offset
) VALUES (
  $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17
);

-- name: MarkTextAnalyzed :exec
UPDATE texts
SET analyzed_at = NOW()
WHERE id = $1;

-- name: MarkTextTranslated :exec
UPDATE texts SET translated_at = NOW() WHERE id = $1;

-- name: MarkTextAudioAligned :exec
UPDATE texts SET audio_aligned_at = NOW() WHERE id = $1;

-- name: ListTextIDsWithTokenAudioTimings :many
-- Transitional fallback for rows aligned before texts.audio_aligned_at
-- existed; drop once the backfill migration has run in production.
SELECT DISTINCT tat.text_id
FROM text_audio_tracks tat
JOIN text_token_audio_timings tm ON tm.track_id = tat.id
WHERE tat.text_id = ANY(@text_ids::uuid[]);

-- name: BulkUpdateTokenTranslations :exec
-- Every token in one translated batch, in a single statement. The
-- document-wide pass writes hundreds of tokens, and a statement each is
-- hundreds of round trips inside one transaction. The token-scoped
-- enrichment job a learner triggers by saving a word goes through here too,
-- as a batch of one.
--
-- The batch arrives as JSONB rather than parallel arrays because
-- alt_translations is itself TEXT[]: unnest() over a TEXT[][] flattens it,
-- losing the per-row grouping. Each element is
-- {"position": int, "translation": text, "alts": [text],
--  "lexeme_sense_id": uuid-or-empty-string}.
UPDATE text_tokens t
SET translation      = v.translation,
    alt_translations = v.alt_translations,
    lexeme_sense_id  = v.lexeme_sense_id
FROM (
  SELECT (e->>'position')::int AS position,
         e->>'translation'     AS translation,
         ARRAY(SELECT jsonb_array_elements_text(e->'alts')) AS alt_translations,
         NULLIF(e->>'lexeme_sense_id', '')::uuid AS lexeme_sense_id
  FROM jsonb_array_elements(@updates::jsonb) AS e
) v
WHERE t.text_id = @text_id AND t.position = v.position;

-- name: UpdateTextTokenLexeme :exec
-- Backfills the identity on tokens analyzed before dictionary-independent
-- lexeme materialization was added. This keeps save/unsave/status lookup
-- stable after a user saves one of those older tokens.
UPDATE text_tokens
SET lexeme_id = $1
WHERE text_id = $2 AND position = $3;

-- name: GetTextForExcerptPlan :one
-- Locks the text row so the two stages that can trigger planning (translate
-- and align finish independently) never plan the same text twice.
SELECT * FROM texts WHERE id = $1 FOR UPDATE;

-- name: MarkTextExcerptsPlanned :exec
UPDATE texts SET excerpts_planned_at = NOW() WHERE id = $1;

-- name: InsertVideoExcerpt :exec
INSERT INTO video_excerpts (
  text_id, token_start, token_end, start_millis, end_millis, has_audio, text, translation, score
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (text_id, token_start) DO NOTHING;

-- name: ListVideoExcerpts :many
SELECT * FROM video_excerpts WHERE text_id = $1 ORDER BY token_start;

-- name: ListVideoExcerptsForTexts :many
SELECT * FROM video_excerpts WHERE text_id = ANY(@text_ids::uuid[]) ORDER BY text_id, token_start;

-- name: SetTextCourse :exec
UPDATE texts SET language = $2, target_language = $3 WHERE id = $1;

-- name: SetTextAudioTrackLanguage :exec
UPDATE text_audio_tracks SET language = $2 WHERE id = $1;

-- name: SetTextLanguageConfirmationPending :exec
-- The worker paused before formatting because multiple languages are plausible.
UPDATE texts
SET detected_language = $2, detected_language_candidates = $3, language_confirmation_pending = TRUE
WHERE id = $1;

-- name: ClearTextLanguageConfirmation :exec
UPDATE texts SET language_confirmation_pending = FALSE WHERE id = $1;
