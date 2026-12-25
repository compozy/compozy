-- name: InsertLoopExecution :exec
INSERT INTO loop_executions (
    id, profile_id, workspace_id, loop_run_id, kind,
    generation, node_id, item_index, attempt, cell_epoch, goal_control_epoch,
    status, recovery_count, max_attempts, previous_execution_id, failure_kind,
    worktree_id, resolved_worktree_mode, resolved_worktree_ref,
    origin_kind, origin_ref, idempotency_key, priority,
    metadata_json, tokens_used, queued_at
) VALUES (
    sqlc.arg(id), sqlc.arg(profile_id), sqlc.arg(workspace_id), sqlc.arg(loop_run_id), sqlc.arg(kind),
    sqlc.narg(generation), sqlc.narg(node_id), sqlc.narg(item_index), sqlc.arg(attempt),
    sqlc.narg(cell_epoch), sqlc.narg(goal_control_epoch),
    sqlc.arg(status), sqlc.arg(recovery_count), sqlc.arg(max_attempts),
    sqlc.narg(previous_execution_id), sqlc.arg(failure_kind),
    sqlc.narg(worktree_id), sqlc.arg(resolved_worktree_mode), sqlc.arg(resolved_worktree_ref),
    sqlc.arg(origin_kind), sqlc.arg(origin_ref), sqlc.narg(idempotency_key), sqlc.arg(priority),
    sqlc.narg(metadata_json), sqlc.arg(tokens_used), sqlc.arg(queued_at)
);

-- name: GetLoopExecutionByID :one
SELECT e.*, CAST(COALESCE(lr.loop_name, '') AS TEXT) AS loop_name
FROM loop_executions AS e
LEFT JOIN loop_runs AS lr ON lr.id = e.loop_run_id
WHERE e.id = sqlc.arg(id);

-- name: GetScopedLoopExecution :one
SELECT
    e.id, e.profile_id, e.workspace_id, e.loop_run_id, e.kind,
    e.generation, e.node_id, e.item_index, e.attempt, e.cell_epoch, e.goal_control_epoch,
    e.status, e.recovery_count, e.max_attempts, e.previous_execution_id, e.failure_kind,
    e.claimed_by_kind, e.claimed_by_ref, e.claim_token, e.claim_token_hash,
    e.lease_until, e.heartbeat_at, e.session_id, e.worktree_id,
    e.resolved_worktree_mode, e.resolved_worktree_ref, e.origin_kind, e.origin_ref,
    e.idempotency_key, e.priority, e.metadata_json, e.error,
    e.tokens_used, e.queued_at, e.claimed_at, e.started_at, e.ended_at,
    CAST(COALESCE(lr.loop_name, '') AS TEXT) AS loop_name
FROM loop_executions AS e
LEFT JOIN loop_runs AS lr ON lr.id = e.loop_run_id
WHERE e.id = sqlc.arg(id)
  AND e.loop_run_id = sqlc.arg(loop_run_id)
  AND e.workspace_id = sqlc.arg(workspace_id)
  AND (CAST(sqlc.arg(all_profiles) AS BOOLEAN) OR e.profile_id = sqlc.arg(profile_id));

-- name: GetScopedLoopExecutionDetail :one
SELECT
    e.id, e.profile_id, e.workspace_id, e.loop_run_id, e.kind,
    e.generation, e.node_id, e.item_index, e.attempt, e.cell_epoch, e.goal_control_epoch,
    e.status, e.recovery_count, e.max_attempts, e.previous_execution_id, e.failure_kind,
    e.claimed_by_kind, e.claimed_by_ref, e.claim_token, e.claim_token_hash,
    e.lease_until, e.heartbeat_at, e.session_id, e.worktree_id,
    e.resolved_worktree_mode, e.resolved_worktree_ref, e.origin_kind, e.origin_ref,
    e.idempotency_key, e.priority, e.metadata_json, e.error,
    e.tokens_used, e.queued_at, e.claimed_at, e.started_at, e.ended_at,
    CAST(COALESCE(lr.loop_name, '') AS TEXT) AS loop_name,
    CAST((
        (e.result_json IS NOT NULL AND LENGTH(TRIM(e.result_json, char(9, 10, 13, 32))) > 0)
        OR EXISTS (
            SELECT 1
            FROM loop_generation_outputs AS o
            JOIN loop_output_blobs AS b ON b.output_ref = o.output_ref
            WHERE o.loop_run_id = e.loop_run_id
              AND o.execution_id = e.id
              AND LENGTH(TRIM(b.payload_json, char(9, 10, 13, 32))) > 0
        )
    ) AS INTEGER) AS has_result
FROM loop_executions AS e
LEFT JOIN loop_runs AS lr ON lr.id = e.loop_run_id
WHERE e.id = sqlc.arg(id)
  AND e.loop_run_id = sqlc.arg(loop_run_id)
  AND e.workspace_id = sqlc.arg(workspace_id)
  AND (CAST(sqlc.arg(all_profiles) AS BOOLEAN) OR e.profile_id = sqlc.arg(profile_id));

-- name: InsertLoopExecutionIdempotency :execrows
INSERT OR IGNORE INTO loop_execution_idempotency (
    idempotency_key, origin_kind, origin_ref, execution_id, created_at
) VALUES (
    sqlc.arg(idempotency_key), sqlc.arg(origin_kind), sqlc.arg(origin_ref),
    sqlc.arg(execution_id), sqlc.arg(created_at)
);

-- name: GetLoopExecutionIdempotency :one
SELECT execution_id
FROM loop_execution_idempotency
WHERE idempotency_key = sqlc.arg(idempotency_key)
  AND origin_kind = sqlc.arg(origin_kind)
  AND origin_ref = sqlc.arg(origin_ref);

-- name: InsertLoopExecutionCapability :exec
INSERT OR IGNORE INTO loop_execution_capabilities (
    execution_id, preference, capability_id
) VALUES (
    sqlc.arg(execution_id), sqlc.arg(preference), sqlc.arg(capability_id)
);

-- name: FindOpenCoordinatorExecutionID :one
SELECT id
FROM loop_executions
WHERE loop_run_id = sqlc.arg(loop_run_id)
  AND kind = 'coordinator'
  AND status IN ('queued', 'claimed', 'starting', 'running')
LIMIT 1;

-- name: FindOpenCellExecutionID :one
SELECT id
FROM loop_executions
WHERE loop_run_id = sqlc.arg(loop_run_id)
  AND kind IN ('worker', 'goal_segment')
  AND generation = sqlc.arg(generation)
  AND node_id = sqlc.arg(node_id)
  AND item_index = sqlc.arg(item_index)
  AND status IN ('queued', 'claimed', 'starting', 'running')
LIMIT 1;

-- name: ListLoopExecutionsBySession :many
SELECT e.*, CAST(COALESCE(lr.loop_name, '') AS TEXT) AS loop_name
FROM loop_executions AS e
LEFT JOIN loop_runs AS lr ON lr.id = e.loop_run_id
WHERE e.session_id = sqlc.arg(session_id)
ORDER BY e.queued_at DESC, e.id DESC;

-- name: ListLoopRunExecutions :many
SELECT e.*, CAST(COALESCE(lr.loop_name, '') AS TEXT) AS loop_name
FROM loop_executions AS e
LEFT JOIN loop_runs AS lr ON lr.id = e.loop_run_id
WHERE e.loop_run_id = sqlc.arg(loop_run_id)
ORDER BY e.queued_at ASC, e.id ASC;

-- name: ListOpenLoopExecutions :many
SELECT e.*, CAST(COALESCE(lr.loop_name, '') AS TEXT) AS loop_name
FROM loop_executions AS e INDEXED BY idx_loop_executions_open
LEFT JOIN loop_runs AS lr ON lr.id = e.loop_run_id
WHERE e.status IN ('queued', 'claimed', 'starting', 'running')
ORDER BY e.queued_at ASC, e.id ASC;

-- name: ListSessionActiveExecutionLeases :many
SELECT e.*, CAST(COALESCE(lr.loop_name, '') AS TEXT) AS loop_name
FROM loop_executions AS e
LEFT JOIN loop_runs AS lr ON lr.id = e.loop_run_id
WHERE e.profile_id = sqlc.arg(profile_id)
  AND e.workspace_id = sqlc.arg(workspace_id)
  AND e.session_id = sqlc.arg(session_id)
  AND e.status IN ('claimed', 'starting', 'running')
ORDER BY e.queued_at ASC, e.id ASC;

-- name: GetLoopRunWorkspaceID :one
SELECT workspace_id FROM loop_runs WHERE id = sqlc.arg(id);

-- name: SumLoopExecutionTokens :one
SELECT CAST(
    COALESCE((SELECT SUM(tokens_used) FROM loop_executions WHERE loop_run_id = lr.id), 0) + lr.quarantined_tokens
    AS INTEGER
)
FROM loop_runs AS lr
WHERE lr.id = sqlc.arg(loop_run_id);

-- name: UpdateLoopRunTokens :execrows
UPDATE loop_runs SET tokens_used = sqlc.arg(tokens_used) WHERE id = sqlc.arg(id);

-- name: TransitionLoopCoordinatorBoundary :execrows
UPDATE loop_runs
SET status = sqlc.arg(to_status),
    pause_requested = 0,
    pause_reason = CASE
      WHEN sqlc.arg(to_status) = 'paused' THEN pause_reason
      ELSE NULL
    END,
    generation = CASE
      WHEN sqlc.arg(generation) > generation THEN sqlc.arg(generation)
      ELSE generation
    END,
    active_gate_id = CASE
      WHEN sqlc.arg(to_status) != CAST(sqlc.arg(needs_approval_status) AS TEXT) THEN ''
      ELSE active_gate_id
    END,
    active_human_criteria_json = CASE
      WHEN sqlc.arg(to_status) != CAST(sqlc.arg(needs_approval_status) AS TEXT) THEN '[]'
      ELSE active_human_criteria_json
    END,
    completion_state = CASE
      WHEN sqlc.arg(completion_partial) = 1 THEN 'partial'
      ELSE completion_state
    END,
    completed_at = NULLIF(CAST(sqlc.arg(completed_at) AS TEXT), '')
WHERE id = sqlc.arg(id) AND status = sqlc.arg(from_status);

-- name: UpdateLoopRunGeneration :execrows
UPDATE loop_runs
SET generation = CASE
  WHEN sqlc.arg(generation) > generation THEN sqlc.arg(generation)
  ELSE generation
END
WHERE id = sqlc.arg(id);

-- name: ConsumeLoopBudgetApproval :execrows
UPDATE loop_runs
SET budget_approval_seq = budget_approval_seq - 1
WHERE id = sqlc.arg(id) AND budget_approval_seq > 0;

-- name: ListLiveLoopExecutionIDs :many
SELECT id
FROM loop_executions
WHERE loop_run_id = sqlc.arg(loop_run_id)
  AND status IN ('queued', 'claimed', 'starting', 'running', 'needs_attention')
ORDER BY id;

-- name: UpdateLoopRunNodeTerminal :execrows
UPDATE loop_runs
SET last_progress_at = CASE
  WHEN last_progress_at IS NULL OR last_progress_at < sqlc.arg(terminal_at) THEN sqlc.arg(terminal_at)
  ELSE last_progress_at
END
WHERE id = sqlc.arg(id);

-- name: CancelOpenLoopExecutions :execrows
UPDATE loop_executions
SET status = 'canceled',
    ended_at = sqlc.arg(ended_at),
    error = sqlc.arg(error),
    claim_token = NULL,
    lease_until = NULL,
    heartbeat_at = NULL
WHERE loop_run_id = sqlc.arg(loop_run_id)
  AND status IN ('queued', 'claimed', 'starting', 'running', 'needs_attention');

-- name: GetLoopExecutionOutputBlob :one
SELECT b.payload_json
FROM loop_generation_outputs AS o
JOIN loop_output_blobs AS b ON b.output_ref = o.output_ref
WHERE o.loop_run_id = sqlc.arg(loop_run_id)
  AND o.execution_id = sqlc.arg(execution_id)
LIMIT 1;
