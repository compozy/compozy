-- name: InsertFirstTask :execrows
INSERT INTO first_task_runs (id, profile_id, workspace_id, task_id, state, provider, model, reads_json, idempotency_key, created_at)
VALUES (sqlc.arg(id), sqlc.arg(profile_id), sqlc.narg(workspace_id), sqlc.arg(task_id), 'running',
        sqlc.arg(provider), sqlc.arg(model), sqlc.arg(reads_json), sqlc.arg(idempotency_key), sqlc.arg(created_at))
ON CONFLICT DO NOTHING;

-- name: GetFirstTask :one
SELECT * FROM first_task_runs
WHERE profile_id = sqlc.arg(profile_id) AND workspace_id IS sqlc.narg(workspace_id) AND id = sqlc.arg(id);

-- name: FindFirstTask :one
SELECT * FROM first_task_runs
WHERE profile_id = ? AND idempotency_key = ?;

-- name: ActiveFirstTask :one
SELECT * FROM first_task_runs WHERE profile_id = ? AND state = 'running';

-- name: FinishFirstTask :execrows
UPDATE first_task_runs
SET state = sqlc.arg(state), result = sqlc.arg(result), failure_code = sqlc.arg(failure_code),
    finished_at = sqlc.narg(finished_at)
WHERE id = sqlc.arg(id) AND profile_id = sqlc.arg(profile_id)
  AND workspace_id IS sqlc.narg(workspace_id) AND state = 'running';

-- name: InterruptFirstTasks :exec
UPDATE first_task_runs SET state = 'interrupted', failure_code = 'interrupted', finished_at = ?
WHERE state = 'running';
