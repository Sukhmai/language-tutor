-- name: CreatePronunciationAttempt :one
INSERT INTO pronunciation_attempts (
  user_id, text_id, token_start, token_end, reference_text, language, provider,
  pron_score, accuracy_score, fluency_score, completeness_score, provider_raw,
  prosody_status, audio_storage_key
) VALUES (
  $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14
)
RETURNING *;

-- name: GetPronunciationAttempt :one
-- Caller-scoped read for the polling endpoint: the attempt is only visible to
-- the user who recorded it.
SELECT * FROM pronunciation_attempts
WHERE id = $1 AND user_id = $2;

-- name: GetPronunciationAttemptByID :one
-- Unscoped lookup for the prosody worker, where ownership was already
-- established when the attempt was created and no caller identity is in scope
-- (mirrors GetTextByID).
SELECT * FROM pronunciation_attempts
WHERE id = $1;

-- name: SetPronunciationAttemptProsody :exec
UPDATE pronunciation_attempts
SET prosody_status   = $2,
    pace_ratio       = $3,
    rhythm_score     = $4,
    intonation_score = $5,
    prosody_detail   = $6
WHERE id = $1;

-- name: ClearPronunciationAttemptAudioKey :exec
-- Called after the prosody worker has consumed and deleted the transient R2
-- object, so a stale key is never handed back out.
UPDATE pronunciation_attempts
SET audio_storage_key = NULL
WHERE id = $1;
