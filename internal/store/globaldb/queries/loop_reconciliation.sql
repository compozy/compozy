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

-- name: ListParkedMonitorWaits :many
SELECT run.workspace_id, run.profile_id, run.id, run.loop_name, wait.generation,
  wait.node_id, wait.item_index, wait.issued_epoch, wait.monitor_spec_json,
  wait.next_escalation_at, wait.created_at
FROM loop_node_waits AS wait
JOIN loop_runs AS run ON run.id = wait.loop_run_id
JOIN loop_generation_outputs AS output ON output.loop_run_id = wait.loop_run_id
  AND output.generation = wait.generation AND output.node_id = wait.node_id
  AND output.item_index = wait.item_index
LEFT JOIN loop_node_controls AS control ON control.loop_run_id = wait.loop_run_id
  AND control.node_id = wait.node_id
WHERE wait.kind = 'monitor' AND wait.claim_state = 'waiting'
  AND output.status = 'waiting' AND output.epoch = wait.issued_epoch
  AND wait.monitor_spec_json IS NOT NULL
  AND run.status NOT IN ('paused','done','no-op','blocked','failed','exhausted','stalled','canceled')
  AND COALESCE(control.paused, 0) = 0 AND COALESCE(control.quarantined, 0) = 0
  AND COALESCE(control.cancel_state, '') = ''
ORDER BY run.workspace_id, run.id, wait.generation, wait.node_id, wait.item_index;
