-- name: InsertFirstTask :execrows
INSERT INTO first_task_runs (id, profile_id, workspace_id, task_id, state, provider, model, reads_json, idempotency_key, created_at)
VALUES (?, ?, ?, ?, 'running', ?, ?, ?, ?, ?)
ON CONFLICT DO NOTHING;

-- name: GetFirstTask :one
SELECT * FROM first_task_runs WHERE profile_id = ? AND workspace_id = ? AND id = ?;

-- name: FindFirstTask :one
SELECT * FROM first_task_runs
WHERE profile_id = ? AND idempotency_key = ?;

-- name: ActiveFirstTask :one
SELECT * FROM first_task_runs WHERE profile_id = ? AND state = 'running';

-- name: FinishFirstTask :execrows
UPDATE first_task_runs SET state = ?, result = ?, failure_code = ?, finished_at = ?
WHERE id = ? AND profile_id = ? AND workspace_id = ? AND state = 'running';

-- name: InterruptFirstTasks :exec
UPDATE first_task_runs SET state = 'interrupted', failure_code = 'interrupted', finished_at = ?
WHERE state = 'running';
