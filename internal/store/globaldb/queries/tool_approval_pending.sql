-- name: CreatePendingToolApproval :one
INSERT INTO tool_approval_pending (
  profile_id, approval_id, workspace_id, invocation_id, target_kind, tool_id, target_json,
  origin, command_id, args_json, approval_status, requested_at, expires_at,
  session_id, instance_id, executor_key, request_digest, input_digest, editable_json
) VALUES (
  sqlc.arg(profile_id),
  sqlc.arg(approval_id), sqlc.arg(workspace_id), sqlc.arg(invocation_id),
  sqlc.arg(target_kind), sqlc.narg(tool_id), sqlc.arg(target_json),
  sqlc.arg(origin), sqlc.narg(command_id), sqlc.arg(args_json), 'pending',
  sqlc.arg(requested_at), sqlc.arg(expires_at),
  sqlc.narg(session_id), sqlc.narg(instance_id), sqlc.arg(executor_key),
  sqlc.arg(request_digest), sqlc.arg(input_digest), sqlc.arg(editable_json)
)
RETURNING *;

-- name: GetPendingToolApproval :one
SELECT *
FROM tool_approval_pending
WHERE approval_id = sqlc.arg(approval_id);

-- name: GetMatchingHeldApproval :one
SELECT * FROM tool_approval_pending
WHERE profile_id = sqlc.arg(profile_id)
  AND instance_id = sqlc.narg(instance_id)
  AND session_id = sqlc.narg(session_id)
  AND origin = sqlc.arg(origin)
  AND executor_key = sqlc.arg(executor_key)
  AND request_digest = sqlc.arg(request_digest)
  AND (approval_status = 'pending' OR
       (origin = 'provider_request' AND approval_status = 'approved'
         AND grant_state IN ('waiting','ready')))
ORDER BY requested_at DESC, approval_id DESC LIMIT 1;

-- name: ResolvePendingToolApproval :one
UPDATE tool_approval_pending
SET approval_status = sqlc.arg(approval_status),
    resolved_at = sqlc.arg(resolved_at),
    decided_by = sqlc.arg(decided_by),
    decision_note = sqlc.arg(decision_note),
    original_args_json = CASE WHEN sqlc.narg(edited_args) IS NOT NULL THEN args_json ELSE original_args_json END,
    args_json = coalesce(sqlc.narg(edited_args), args_json),
    input_digest = coalesce(sqlc.narg(edited_digest), input_digest),
    execution_status = CASE
      WHEN sqlc.arg(approval_status) = 'approved' AND origin <> 'provider_request' THEN 'dispatching'
      ELSE execution_status
    END,
    resume_fence = CASE
      WHEN sqlc.arg(approval_status) = 'approved' AND origin <> 'provider_request' THEN 1
      ELSE resume_fence
    END,
    grant_state = CASE
      WHEN sqlc.arg(approval_status) = 'approved' AND origin = 'provider_request' THEN 'waiting'
      ELSE grant_state
    END,
    wake_state = CASE
      WHEN origin IN ('hosted_tool','provider_request')
        AND (sqlc.arg(approval_status) = 'denied'
          OR sqlc.arg(approval_status) = 'timeout'
          OR (sqlc.arg(approval_status) = 'canceled' AND sqlc.arg(decided_by) = 'human')
          OR (sqlc.arg(approval_status) = 'approved' AND origin = 'provider_request'))
      THEN 'due' ELSE wake_state END
WHERE approval_id = sqlc.arg(approval_id)
  AND approval_status = 'pending'
  AND (sqlc.narg(edited_args) IS NULL OR
       (origin = 'hosted_tool' AND sqlc.arg(approval_status) = 'approved'
        AND sqlc.arg(decided_by) = 'human' AND input_digest = sqlc.narg(previous_digest)))
  AND (origin IN ('palette','component')
    OR (sqlc.arg(approval_status) = 'timeout' AND expires_at <= sqlc.arg(resolved_at))
    OR (sqlc.arg(approval_status) <> 'timeout' AND expires_at > sqlc.arg(resolved_at)))
RETURNING *;

-- name: ClaimHostedApproval :execrows
UPDATE tool_approval_pending SET dispatch_started_at = sqlc.narg(dispatch_started_at)
WHERE approval_id = sqlc.arg(approval_id)
  AND origin = 'hosted_tool' AND approval_status = 'approved'
  AND execution_status = 'dispatching' AND dispatch_started_at IS NULL AND resume_fence = 1
  AND EXISTS (SELECT 1 FROM agent_instances AS i
              WHERE i.id = tool_approval_pending.instance_id AND i.state IN ('active','paused') AND i.archived_at IS NULL);

-- name: CompleteToolApprovalExecution :one
UPDATE tool_approval_pending
SET execution_status = sqlc.arg(execution_status),
    result_json = sqlc.narg(result_json),
    error_json = sqlc.narg(error_json),
    executed_at = sqlc.arg(executed_at),
    wake_state = CASE WHEN origin = 'hosted_tool'
       AND EXISTS (SELECT 1 FROM agent_instances AS i
                   WHERE i.id = tool_approval_pending.instance_id AND i.archived_at IS NULL)
      THEN 'due' ELSE wake_state END
WHERE approval_id = sqlc.arg(approval_id)
  AND approval_status = 'approved'
  AND execution_status = 'dispatching'
  AND resume_fence = 1
RETURNING *;

-- name: ExpirePendingToolApprovals :many
UPDATE tool_approval_pending
SET approval_status = 'timeout', resolved_at = sqlc.arg(resolved_at),
    decided_by = 'system',
    wake_state = CASE WHEN origin IN ('hosted_tool','provider_request') THEN 'due' ELSE wake_state END
WHERE approval_status = 'pending'
  AND expires_at <= sqlc.arg(resolved_at)
RETURNING *;

-- name: ExpireHeldReadyGrants :exec
UPDATE tool_approval_pending SET grant_state='expired'
WHERE grant_state='ready' AND grant_expires_at <= sqlc.narg(now_ms);

-- name: ExpireHeldReadyGrant :exec
UPDATE tool_approval_pending SET grant_state='expired'
WHERE approval_id=sqlc.arg(approval_id) AND grant_state='ready' AND grant_expires_at <= sqlc.narg(now_ms);

-- name: RecoverDispatchingToolApprovals :many
UPDATE tool_approval_pending
SET execution_status = CASE WHEN origin='hosted_tool' AND dispatch_started_at IS NULL THEN 'dispatching' ELSE 'uncertain' END,
    executed_at = CASE WHEN origin='hosted_tool' AND dispatch_started_at IS NULL THEN NULL ELSE sqlc.narg(executed_at) END,
    wake_state = CASE WHEN origin='hosted_tool' AND dispatch_started_at IS NOT NULL
        AND EXISTS (SELECT 1 FROM agent_instances AS i
                    WHERE i.id = tool_approval_pending.instance_id AND i.archived_at IS NULL)
      THEN 'due' ELSE wake_state END
WHERE approval_status = 'approved'
  AND execution_status = 'dispatching'
  AND resume_fence = 1
RETURNING *;

-- name: ListPendingToolApprovals :many
SELECT * FROM tool_approval_pending
WHERE approval_status = 'pending'
ORDER BY expires_at, approval_id;

-- name: ListHeldApprovals :many
SELECT * FROM tool_approval_pending
WHERE profile_id = sqlc.arg(profile_id)
  AND origin IN ('hosted_tool','provider_request')
  AND (sqlc.narg(instance_id) IS NULL OR instance_id = sqlc.narg(instance_id))
  AND (sqlc.narg(session_id) IS NULL OR session_id = sqlc.narg(session_id))
  AND (sqlc.arg(approval_status) = 'all' OR approval_status = sqlc.arg(approval_status))
ORDER BY requested_at DESC, approval_id;
