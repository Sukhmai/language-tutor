-- name: CreateComprehensionSession :one
INSERT INTO comprehension_sessions (thread_id, source_text_id, question_count, model)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: GetComprehensionSessionForThread :one
SELECT cs.*
FROM comprehension_sessions cs
JOIN threads th ON th.id = cs.thread_id
WHERE cs.thread_id = $1 AND th.user_id = $2;

-- name: GetComprehensionSessionByID :one
SELECT * FROM comprehension_sessions WHERE id = $1;

-- name: SetComprehensionGenerating :exec
UPDATE comprehension_sessions
SET generation_status = 'generating', failure_message = NULL
WHERE id = $1 AND generation_status IN ('queued', 'failed');

-- name: MarkComprehensionGenerated :exec
UPDATE comprehension_sessions
SET generation_status = 'ready', generated_at = NOW(), failure_message = NULL
WHERE id = $1;

-- name: MarkComprehensionGenerationFailed :exec
UPDATE comprehension_sessions
SET generation_status = 'failed', failure_message = $2
WHERE id = $1;

-- name: DeleteComprehensionQuestions :exec
DELETE FROM comprehension_questions WHERE session_id = $1;

-- name: CreateComprehensionQuestion :exec
INSERT INTO comprehension_questions (session_id, position, prompt, reference_answer, rubric, evidence)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: ListComprehensionQuestions :many
SELECT * FROM comprehension_questions WHERE session_id = $1 ORDER BY position;

-- name: CreateComprehensionAttempt :one
INSERT INTO comprehension_attempts (session_id, user_id, model)
VALUES ($1, $2, $3)
RETURNING *;

-- name: GetLatestComprehensionAttempt :one
SELECT * FROM comprehension_attempts
WHERE session_id = $1 AND user_id = $2
ORDER BY created_at DESC, id DESC
LIMIT 1;

-- name: GetComprehensionAttemptForUser :one
SELECT ca.*
FROM comprehension_attempts ca
JOIN comprehension_sessions cs ON cs.id = ca.session_id
JOIN threads th ON th.id = cs.thread_id
WHERE ca.id = $1 AND th.user_id = $2;

-- name: GetComprehensionAttemptByID :one
SELECT * FROM comprehension_attempts WHERE id = $1;

-- name: UpsertComprehensionAnswer :exec
INSERT INTO comprehension_answers (attempt_id, question_id, answer)
VALUES ($1, $2, $3)
ON CONFLICT (attempt_id, question_id)
DO UPDATE SET answer = EXCLUDED.answer, updated_at = NOW();

-- name: ListComprehensionAnswers :many
SELECT * FROM comprehension_answers WHERE attempt_id = $1 ORDER BY question_id;

-- name: MarkComprehensionAttemptGrading :execrows
UPDATE comprehension_attempts
SET status = 'grading', submitted_at = NOW(), failure_message = NULL
WHERE id = $1 AND status = 'draft';

-- name: MarkComprehensionAttemptGraded :exec
UPDATE comprehension_attempts
SET status = 'graded', graded_at = NOW(), failure_message = NULL
WHERE id = $1;

-- name: MarkComprehensionAttemptFailed :exec
UPDATE comprehension_attempts
SET status = 'failed', failure_message = $2
WHERE id = $1;

-- name: UpsertComprehensionAnswerGrade :exec
INSERT INTO comprehension_answer_grades (answer_id, score, feedback, correction, evidence)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (answer_id)
DO UPDATE SET score = EXCLUDED.score, feedback = EXCLUDED.feedback,
              correction = EXCLUDED.correction, evidence = EXCLUDED.evidence,
              created_at = NOW();

-- name: ListComprehensionGrades :many
SELECT cag.*
FROM comprehension_answer_grades cag
JOIN comprehension_answers ca ON ca.id = cag.answer_id
WHERE ca.attempt_id = $1;
