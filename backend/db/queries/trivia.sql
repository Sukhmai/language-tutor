-- name: GetActiveTriviaRun :one
SELECT * FROM trivia_runs WHERE user_id=$1 AND language=$2 AND status='active' LIMIT 1;

-- name: GetTriviaRunByID :one
SELECT * FROM trivia_runs WHERE id=$1 AND user_id=$2;

-- name: CreateTriviaRun :one
INSERT INTO trivia_runs(user_id,language) VALUES($1,$2) RETURNING *;

-- name: GetTriviaRunItems :many
SELECT * FROM trivia_run_items WHERE run_id=$1 ORDER BY position;

-- name: GetTriviaPersonalBest :one
SELECT COALESCE(MAX(solved_count),0)::int FROM trivia_runs WHERE user_id=$1 AND language=$2 AND status='completed';

-- name: CountReadyTriviaInventory :one
SELECT COUNT(*) FROM trivia_question_inventory WHERE user_id=$1 AND language=$2 AND status='ready';

-- name: CreateTriviaGenerationBatch :one
INSERT INTO trivia_generation_batches(user_id,language,requested_count) VALUES($1,$2,$3)
ON CONFLICT (user_id,language) WHERE status IN ('pending','running') DO NOTHING RETURNING *;

-- name: GetTriviaRunItem :one
SELECT * FROM trivia_run_items WHERE id=$1 AND run_id=$2;

-- name: ListTriviaRuns :many
-- Completed runs since a cutoff, for the rail's Today list and the hub's last-run tile strip.
SELECT id, completed_at, solved_count
FROM trivia_runs
WHERE user_id = sqlc.arg(user_id) AND language = sqlc.arg(language) AND status = 'completed'
  AND completed_at >= sqlc.arg(since)::timestamptz
ORDER BY completed_at DESC
LIMIT sqlc.arg(lim);

-- name: GetPreviousTriviaSolvedCount :one
-- The most recently completed run's score before the given completion time, for the recap delta.
SELECT COALESCE(
  (SELECT solved_count FROM trivia_runs
   WHERE user_id = sqlc.arg(user_id) AND language = sqlc.arg(language) AND status = 'completed'
     AND completed_at < sqlc.arg(before)::timestamptz
   ORDER BY completed_at DESC LIMIT 1),
  0
)::int;
