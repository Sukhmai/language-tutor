-- name: GetActiveWelcomeLesson :one
SELECT * FROM welcome_lessons WHERE active AND language = $1 AND target_language = $2;

-- name: GetWelcomeLesson :one
SELECT * FROM welcome_lessons WHERE version = $1;

-- name: InsertWelcomeLesson :one
INSERT INTO welcome_lessons (version, language, target_language, title, payload, audio_asset_id)
VALUES ($1, $2, $3, $4, $5, $6) RETURNING *;

-- name: DeactivateWelcomeLessons :exec
UPDATE welcome_lessons SET active = FALSE WHERE language = $1 AND target_language = $2;

-- name: ActivateWelcomeLesson :exec
UPDATE welcome_lessons SET active = TRUE WHERE id = $1;

-- name: ClaimWelcomeProvision :one
INSERT INTO welcome_provisions (user_id, language, target_language, lesson_id)
VALUES ($1, $2, $3, $4)
ON CONFLICT (user_id, language, target_language) DO NOTHING RETURNING user_id;

-- name: CompleteWelcomeProvision :exec
UPDATE welcome_provisions SET text_id = $4
WHERE user_id = $1 AND language = $2 AND target_language = $3;

-- name: GetWelcomeForText :one
SELECT w.version, w.language, w.target_language FROM welcome_provisions p
JOIN welcome_lessons w ON w.id = p.lesson_id WHERE p.text_id = $1 AND p.user_id = $2;

-- name: SnapshotWelcomeText :one
SELECT jsonb_build_object(
    'text', to_jsonb(t) - 'id' - 'user_id' - 'thread_id' - 'created_at',
    'tokens', COALESCE((SELECT jsonb_agg(to_jsonb(tok) - 'id' - 'text_id' ORDER BY position) FROM text_tokens tok WHERE text_id = t.id), '[]'::jsonb),
    'sentences', COALESCE((SELECT jsonb_agg(to_jsonb(s) - 'id' - 'text_id' - 'created_at' ORDER BY position) FROM text_sentence_translations s WHERE text_id = t.id), '[]'::jsonb),
    'track', (SELECT to_jsonb(a) - 'id' - 'text_id' - 'created_at' FROM text_audio_tracks a WHERE text_id = t.id AND kind = 'original'),
    'timings', COALESCE((SELECT jsonb_agg(jsonb_build_object('position', tok.position, 'start_millis', tm.start_millis, 'end_millis', tm.end_millis, 'confidence', tm.confidence) ORDER BY tok.position)
      FROM text_token_audio_timings tm JOIN text_tokens tok ON tok.id = tm.text_token_id WHERE tok.text_id = t.id), '[]'::jsonb),
    'excerpts', COALESCE((SELECT jsonb_agg(to_jsonb(e) - 'text_id' - 'created_at' ORDER BY token_start) FROM video_excerpts e WHERE e.text_id = t.id), '[]'::jsonb)
)::jsonb AS payload FROM texts t WHERE t.id = $1;

-- name: CloneWelcomeText :one
INSERT INTO texts (user_id, thread_id, content, language, target_language, source, url,
 analyzed_at, translated_at, transcript_downloaded_at, transcript_formatted_at,
 transcript_source, audio_downloaded_at, transcribed_at, excerpts_planned_at)
SELECT sqlc.arg(user_id), sqlc.arg(thread_id), t.content, t.language, t.target_language, 'youtube', t.url,
 t.analyzed_at, t.translated_at, t.transcript_downloaded_at, t.transcript_formatted_at,
 t.transcript_source, t.audio_downloaded_at, t.transcribed_at,
 -- Only payloads that snapshotted a plan (v3+) are planned; older versions stay
 -- unplanned rather than getting a false empty plan.
 CASE WHEN sqlc.arg(payload)::jsonb ? 'excerpts' THEN NOW() END
FROM jsonb_populate_record(NULL::texts, sqlc.arg(payload)::jsonb->'text') t RETURNING *;

-- name: CloneWelcomeTokens :exec
INSERT INTO text_tokens (text_id, position, surface, lemma, pos, tense, mood, person, number,
 frequency, frequency_rank, translation, alt_translations, lexeme_id, lexeme_sense_id, start_offset, end_offset)
SELECT sqlc.arg(text_id), position, surface, lemma, pos, tense, mood, person, number,
 frequency, frequency_rank, translation, alt_translations, lexeme_id, lexeme_sense_id, start_offset, end_offset
FROM jsonb_populate_recordset(NULL::text_tokens, sqlc.arg(payload)::jsonb->'tokens');

-- name: CloneWelcomeSentences :exec
INSERT INTO text_sentence_translations (text_id, position, source_start_offset, source_end_offset, token_start, token_end, source_text, translation, chunks)
SELECT sqlc.arg(text_id), position, source_start_offset, source_end_offset, token_start, token_end, source_text, translation, COALESCE(chunks, '[]'::jsonb)
FROM jsonb_populate_recordset(NULL::text_sentence_translations, sqlc.arg(payload)::jsonb->'sentences');

-- name: CloneWelcomeAudio :exec
INSERT INTO text_audio_tracks (text_id, audio_asset_id, kind, language, waveform_peaks, waveform_peak_hz)
SELECT sqlc.arg(text_id), audio_asset_id, kind, language, waveform_peaks, waveform_peak_hz
FROM jsonb_populate_record(NULL::text_audio_tracks, NULLIF(sqlc.arg(payload)::jsonb->'track', 'null'::jsonb))
WHERE audio_asset_id IS NOT NULL;

-- name: CloneWelcomeTimings :exec
INSERT INTO text_token_audio_timings (track_id, text_token_id, start_millis, end_millis, confidence)
SELECT a.id, t.id, tm.start_millis, tm.end_millis, tm.confidence
FROM jsonb_to_recordset(sqlc.arg(payload)::jsonb->'timings') tm(position int, start_millis int, end_millis int, confidence double precision)
JOIN text_tokens t ON t.position = tm.position AND t.text_id = sqlc.arg(text_id)
JOIN text_audio_tracks a ON a.text_id = t.text_id AND a.kind = 'original';

-- name: CloneWelcomeExcerpts :exec
INSERT INTO video_excerpts (text_id, token_start, token_end, start_millis, end_millis, has_audio, text, translation, score)
SELECT sqlc.arg(text_id), token_start, token_end, start_millis, end_millis, has_audio, text, translation, score
FROM jsonb_populate_recordset(NULL::video_excerpts, COALESCE(sqlc.arg(payload)::jsonb->'excerpts', '[]'::jsonb));

-- name: GetWelcomeLessonByID :one
SELECT * FROM welcome_lessons WHERE id = $1;

-- name: GetWelcomeLessonAudio :one
-- The stored audio object behind a welcome lesson, for anonymous playback.
SELECT aa.storage_key, aa.content_type
FROM welcome_lessons w JOIN audio_assets aa ON aa.id = w.audio_asset_id
WHERE w.id = $1;

-- name: ListWelcomeVideoURLs :many
-- Every video URL a welcome lesson has ever shipped with, so threads cloned
-- from any version can be recognised as onboarding material.
SELECT DISTINCT (payload->'text'->>'url')::text AS url
FROM welcome_lessons
WHERE payload->'text'->>'url' IS NOT NULL;

-- name: ClearTextTokenGlosses :exec
-- Resets a cloned draft's glosses before it is re-translated into another
-- language, so nothing from the source language's glosses survives.
UPDATE text_tokens
SET translation = '', alt_translations = '{}', lexeme_sense_id = NULL
WHERE text_id = $1;

-- name: SetTextTokenDictionaryGloss :exec
-- Writes a token's instant dictionary gloss in place (token ids, and the audio
-- timings that reference them, stay put). Used when a cloned lesson is
-- re-glossed for another language.
UPDATE text_tokens
SET translation = @translation, alt_translations = @alt_translations, lexeme_sense_id = @lexeme_sense_id
WHERE text_id = @text_id AND position = @position;
