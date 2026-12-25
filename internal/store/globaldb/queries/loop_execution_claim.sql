-- name: CountActiveCoordinatorExecutionLeases :one
SELECT COUNT(1)
FROM loop_executions
WHERE kind = 'coordinator'
  AND status IN ('claimed', 'starting', 'running')
  AND lease_until IS NOT NULL
  AND lease_until > sqlc.arg(now);

-- name: CountActiveWorkspaceExecutionLeases :one
SELECT COUNT(1)
FROM loop_executions AS e
WHERE e.workspace_id = sqlc.arg(workspace_id)
  AND e.kind <> 'coordinator'
  AND e.status IN ('claimed', 'starting', 'running')
  AND e.lease_until IS NOT NULL
  AND e.lease_until > sqlc.arg(now)
  AND NOT EXISTS (
      SELECT 1 FROM loop_goal_checkpoints AS gc
      WHERE gc.loop_run_id = e.loop_run_id
        AND gc.generation = e.generation
        AND gc.node_id = e.node_id
        AND gc.item_index = e.item_index
        AND gc.execution_id = e.id
        AND gc.phase = 'waiting'
  );

-- name: CheckLoopExecutionClaimEligibility :one
SELECT EXISTS (
    SELECT 1
    FROM loop_executions AS e
    JOIN loop_runs AS lr ON lr.id = e.loop_run_id
    JOIN profiles AS p ON p.id = e.profile_id
    WHERE e.id = sqlc.arg(id)
      AND e.status = 'queued'
      AND COALESCE(e.cell_epoch, 0) = sqlc.arg(cell_epoch)
      AND p.state = 'active'
      AND NOT EXISTS (
          SELECT 1 FROM profile_lifecycle_ops AS plo
          WHERE plo.profile_id = p.id AND plo.status <> 'done'
      )
      AND NOT EXISTS (
          SELECT 1 FROM scheduler_pause AS sp WHERE sp.id = 1 AND sp.paused = 1
      )
      AND lr.historical = 0
      AND (
          (e.kind = 'coordinator' AND lr.status IN ('running', 'watching'))
          OR (
              e.kind IN ('worker', 'goal_segment')
              AND lr.status = 'running'
              AND NOT EXISTS (
                  SELECT 1 FROM loop_node_controls AS lnc
                  WHERE lnc.loop_run_id = e.loop_run_id
                    AND lnc.node_id = e.node_id
                    AND (
                        lnc.paused = 1
                        OR lnc.quarantined = 1
                        OR COALESCE(lnc.cancel_state, '') <> ''
                    )
              )
              AND NOT EXISTS (
                  SELECT 1 FROM loop_node_lane_pauses AS lnlp
                  WHERE lnlp.loop_run_id = e.loop_run_id
                    AND lnlp.generation = e.generation
                    AND lnlp.node_id = e.node_id
                    AND lnlp.item_index = e.item_index
              )
          )
      )
);

-- name: ClaimLoopExecution :execrows
UPDATE loop_executions
SET status = 'claimed',
    claimed_by_kind = sqlc.arg(claimed_by_kind),
    claimed_by_ref = sqlc.arg(claimed_by_ref),
    claim_token = sqlc.arg(claim_token),
    claim_token_hash = sqlc.arg(claim_token_hash),
    claimed_at = sqlc.arg(claimed_at),
    heartbeat_at = sqlc.arg(heartbeat_at),
    lease_until = sqlc.arg(lease_until),
    session_id = NULL
WHERE id = sqlc.arg(id)
  AND status = 'queued'
  AND COALESCE(cell_epoch, 0) = sqlc.arg(cell_epoch);

-- name: StartLoopExecution :execrows
UPDATE loop_executions
SET status = sqlc.arg(to_status),
    started_at = CASE
      WHEN sqlc.arg(to_status) = 'running' AND started_at IS NULL THEN sqlc.arg(at)
      ELSE started_at
    END
WHERE id = sqlc.arg(id)
  AND status = sqlc.arg(from_status)
  AND claim_token_hash = sqlc.arg(claim_token_hash);

-- name: BindLoopExecutionSession :execrows
UPDATE loop_executions
SET session_id = sqlc.arg(session_id)
WHERE id = sqlc.arg(id)
  AND status IN ('claimed', 'starting', 'running')
  AND claim_token_hash = sqlc.arg(claim_token_hash);

-- name: HeartbeatLoopExecution :execrows
UPDATE loop_executions
SET heartbeat_at = sqlc.arg(heartbeat_at),
    lease_until = sqlc.arg(lease_until),
    tokens_used = CASE
      WHEN sqlc.arg(tokens_used) > tokens_used THEN sqlc.arg(tokens_used)
      ELSE tokens_used
    END
WHERE id = sqlc.arg(id)
  AND status IN ('claimed', 'starting', 'running')
  AND claim_token_hash = sqlc.arg(claim_token_hash);

-- name: ReleaseLoopExecution :execrows
UPDATE loop_executions
SET status = 'queued',
    claimed_by_kind = NULL,
    claimed_by_ref = NULL,
    claim_token = NULL,
    claim_token_hash = NULL,
    lease_until = NULL,
    heartbeat_at = NULL,
    session_id = NULL
WHERE id = sqlc.arg(id)
  AND status IN ('claimed', 'starting', 'running');

-- name: SettleLoopExecution :execrows
UPDATE loop_executions
SET status = sqlc.arg(status),
    result_json = sqlc.narg(result_json),
    error = sqlc.narg(error),
    failure_kind = sqlc.arg(failure_kind),
    tokens_used = CASE
      WHEN sqlc.arg(tokens_used) > tokens_used THEN sqlc.arg(tokens_used)
      ELSE tokens_used
    END,
    metadata_json = COALESCE(sqlc.narg(metadata_json), metadata_json),
    ended_at = sqlc.arg(ended_at),
    claim_token = NULL,
    lease_until = NULL,
    heartbeat_at = NULL
WHERE id = sqlc.arg(id)
  AND status IN ('claimed', 'starting', 'running')
  AND claim_token_hash = sqlc.arg(claim_token_hash);

-- name: SettleLoopExecutionByCommand :execrows
UPDATE loop_executions
SET status = sqlc.arg(status),
    result_json = sqlc.narg(result_json),
    error = sqlc.narg(error),
    failure_kind = sqlc.arg(failure_kind),
    tokens_used = CASE
      WHEN sqlc.arg(tokens_used) > tokens_used THEN sqlc.arg(tokens_used)
      ELSE tokens_used
    END,
    metadata_json = COALESCE(sqlc.narg(metadata_json), metadata_json),
    ended_at = sqlc.arg(ended_at),
    claim_token = NULL,
    lease_until = NULL,
    heartbeat_at = NULL
WHERE id = sqlc.arg(id)
  AND loop_run_id = sqlc.arg(loop_run_id)
  AND profile_id = sqlc.arg(profile_id)
  AND workspace_id = sqlc.arg(workspace_id)
  AND status = sqlc.arg(expected_status)
  AND COALESCE(session_id, '') = COALESCE(sqlc.narg(expected_session_id), '')
  AND COALESCE(claim_token_hash, '') = COALESCE(sqlc.narg(expected_claim_token_hash), '')
  AND COALESCE(lease_until, '') = COALESCE(sqlc.narg(expected_lease_until), '');

-- name: CompleteCoordinatorExecution :execrows
UPDATE loop_executions
SET status = 'completed',
    lease_until = NULL,
    heartbeat_at = NULL,
    claim_token = NULL,
    ended_at = sqlc.arg(ended_at),
    error = NULL,
    result_json = sqlc.narg(result_json),
    tokens_used = CASE
      WHEN sqlc.arg(tokens_used) > tokens_used THEN sqlc.arg(tokens_used)
      ELSE tokens_used
    END
WHERE id = sqlc.arg(id)
  AND kind = 'coordinator'
  AND status IN ('claimed', 'starting', 'running')
  AND claim_token_hash = sqlc.arg(claim_token_hash);

-- name: RecoverBootRequeueExecution :execrows
UPDATE loop_executions
SET status = 'queued',
    claimed_by_kind = NULL,
    claimed_by_ref = NULL,
    claim_token = NULL,
    claim_token_hash = NULL,
    lease_until = NULL,
    heartbeat_at = NULL,
    session_id = NULL,
    started_at = NULL
WHERE id = sqlc.arg(id)
  AND (status = 'claimed' OR (kind = 'goal_segment' AND status IN ('starting', 'running')));

-- name: RecoverBootMarkRunningExecution :execrows
UPDATE loop_executions
SET status = 'running',
    started_at = COALESCE(started_at, sqlc.arg(started_at))
WHERE id = sqlc.arg(id)
  AND status IN ('claimed', 'starting')
  AND session_id IS NOT NULL
  AND length(trim(session_id)) > 0;

-- name: ListExpiredLoopExecutionIDs :many
SELECT id
FROM loop_executions
WHERE status IN ('claimed', 'starting', 'running')
  AND lease_until IS NOT NULL
  AND lease_until <= sqlc.arg(now)
ORDER BY lease_until ASC, id ASC;

-- name: RequeueExpiredLoopExecution :execrows
UPDATE loop_executions
SET status = 'queued',
    recovery_count = recovery_count + sqlc.arg(recovery_delta),
    claimed_by_kind = NULL,
    claimed_by_ref = NULL,
    claim_token = NULL,
    claim_token_hash = NULL,
    lease_until = NULL,
    heartbeat_at = NULL,
    session_id = NULL
WHERE id = sqlc.arg(id)
  AND status = sqlc.arg(expected_status)
  AND COALESCE(claim_token_hash, '') = COALESCE(sqlc.narg(expected_claim_token_hash), '');

-- name: ExhaustExpiredLoopExecution :execrows
UPDATE loop_executions
SET status = 'needs_attention',
    error = sqlc.arg(error),
    ended_at = sqlc.arg(ended_at),
    claim_token = NULL,
    lease_until = NULL,
    heartbeat_at = NULL
WHERE id = sqlc.arg(id)
  AND status = sqlc.arg(expected_status)
  AND COALESCE(claim_token_hash, '') = COALESCE(sqlc.narg(expected_claim_token_hash), '');

-- name: ListQueuedLoopCoordinatorWorkspaces :many
SELECT DISTINCT e.workspace_id
FROM loop_executions AS e
JOIN loop_runs AS lr ON lr.id = e.loop_run_id
JOIN profiles AS p ON p.id = e.profile_id
WHERE e.kind = 'coordinator'
  AND e.status = 'queued'
  AND lr.historical = 0
  AND lr.status IN ('running', 'watching')
  AND (CAST(sqlc.arg(all_profiles) AS BOOLEAN) OR e.profile_id = sqlc.arg(profile_id))
  AND p.state = 'active'
  AND NOT EXISTS (
      SELECT 1 FROM profile_lifecycle_ops AS plo
      WHERE plo.profile_id = p.id AND plo.status <> 'done'
  )
  AND NOT EXISTS (
      SELECT 1 FROM scheduler_pause AS sp WHERE sp.id = 1 AND sp.paused = 1
  )
ORDER BY e.workspace_id ASC;

-- name: ListLoopExecutionCapabilities :many
SELECT preference, capability_id
FROM loop_execution_capabilities
WHERE execution_id = sqlc.arg(execution_id)
ORDER BY preference ASC, capability_id ASC;
