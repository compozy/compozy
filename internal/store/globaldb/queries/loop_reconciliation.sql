-- name: ListLoopReconciliationCandidates :many
SELECT DISTINCT e.loop_run_id
FROM loop_executions AS e
LEFT JOIN loop_runs AS lr ON lr.id = e.loop_run_id
WHERE e.status IN ('queued', 'claimed', 'starting', 'running', 'needs_attention')
  AND trim(e.loop_run_id) <> ''
  AND (lr.id IS NULL OR lr.status IN ('done', 'no-op', 'blocked', 'failed', 'exhausted', 'stalled', 'canceled'))
ORDER BY e.loop_run_id;

-- name: GetLoopReconciliationStatus :one
SELECT status FROM loop_runs WHERE id = ?;

-- name: ListLoopProvenance :many
SELECT e.id, e.workspace_id, e.metadata_json, e.loop_run_id, lr.loop_name
FROM loop_executions AS e
LEFT JOIN loop_runs AS lr ON lr.id = e.loop_run_id AND lr.workspace_id = e.workspace_id
WHERE e.kind = 'coordinator' AND trim(e.loop_run_id) <> ''
ORDER BY e.queued_at DESC, e.id DESC;

-- name: UpdateLoopProvenance :execrows
UPDATE loop_executions
SET metadata_json = sqlc.arg(metadata)
WHERE id = sqlc.arg(id) AND metadata_json IS sqlc.narg(previous_metadata);
