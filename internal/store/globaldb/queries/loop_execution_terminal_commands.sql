-- name: InsertLoopExecutionTerminalCommand :execrows
INSERT INTO loop_execution_terminal_commands (
    command_id,
    execution_id,
    loop_run_id,
    workspace_id,
    kind,
    phase,
    source_status,
    source_session_id,
    source_claim_token_hash,
    source_lease_until,
    intent_json,
    actor_json,
    command_at,
    admitted_at,
    updated_at
)
SELECT
    sqlc.arg(command_id),
    e.id,
    e.loop_run_id,
    e.workspace_id,
    sqlc.arg(kind),
    sqlc.arg(phase),
    sqlc.arg(source_status),
    sqlc.arg(source_session_id),
    sqlc.arg(source_claim_token_hash),
    sqlc.narg(source_lease_until),
    sqlc.arg(intent_json),
    sqlc.arg(actor_json),
    sqlc.arg(command_at),
    sqlc.arg(admitted_at),
    sqlc.arg(updated_at)
FROM loop_executions AS e
WHERE e.id = sqlc.arg(execution_id)
  AND e.loop_run_id = sqlc.arg(loop_run_id)
  AND e.profile_id = sqlc.arg(profile_id)
  AND e.workspace_id = sqlc.arg(workspace_id)
  AND e.status = sqlc.arg(source_status)
  AND COALESCE(e.session_id, '') = sqlc.arg(source_session_id)
  AND COALESCE(e.claim_token_hash, '') = sqlc.arg(source_claim_token_hash)
  AND COALESCE(e.lease_until, '') = COALESCE(sqlc.narg(source_lease_until), '')
ON CONFLICT(execution_id) DO NOTHING;

-- name: GetLoopExecutionTerminalCommandByScope :one
SELECT
    cmd.command_id,
    cmd.execution_id,
    cmd.loop_run_id,
    e.profile_id,
    cmd.workspace_id,
    cmd.kind,
    cmd.phase,
    cmd.source_status,
    cmd.source_session_id,
    cmd.source_claim_token_hash,
    cmd.source_lease_until,
    cmd.intent_json,
    cmd.actor_json,
    cmd.command_at,
    cmd.admitted_at,
    cmd.updated_at
FROM loop_execution_terminal_commands AS cmd
JOIN loop_executions AS e ON e.id = cmd.execution_id
WHERE cmd.execution_id = sqlc.arg(execution_id)
  AND cmd.loop_run_id = sqlc.arg(loop_run_id)
  AND e.profile_id = sqlc.arg(profile_id)
  AND cmd.workspace_id = sqlc.arg(workspace_id);

-- name: ListLoopExecutionTerminalCommands :many
SELECT
    cmd.command_id,
    cmd.execution_id,
    cmd.loop_run_id,
    e.profile_id,
    cmd.workspace_id,
    cmd.kind,
    cmd.phase,
    cmd.source_status,
    cmd.source_session_id,
    cmd.source_claim_token_hash,
    cmd.source_lease_until,
    cmd.intent_json,
    cmd.actor_json,
    cmd.command_at,
    cmd.admitted_at,
    cmd.updated_at
FROM loop_execution_terminal_commands AS cmd
JOIN loop_executions AS e ON e.id = cmd.execution_id
ORDER BY cmd.admitted_at ASC, cmd.execution_id ASC;

-- name: AdvanceLoopExecutionTerminalCommandPhase :execrows
UPDATE loop_execution_terminal_commands
SET phase = sqlc.arg(next_phase),
    updated_at = sqlc.arg(updated_at)
WHERE command_id = sqlc.arg(command_id)
  AND execution_id = sqlc.arg(execution_id)
  AND loop_run_id = sqlc.arg(loop_run_id)
  AND workspace_id = sqlc.arg(workspace_id)
  AND phase = sqlc.arg(expected_phase);

-- name: ReleaseLoopExecutionTerminalCommand :execrows
DELETE FROM loop_execution_terminal_commands
WHERE loop_execution_terminal_commands.command_id = sqlc.arg(command_id)
  AND loop_execution_terminal_commands.execution_id = sqlc.arg(execution_id)
  AND loop_execution_terminal_commands.loop_run_id = sqlc.arg(loop_run_id)
  AND loop_execution_terminal_commands.workspace_id = sqlc.arg(workspace_id)
  AND loop_execution_terminal_commands.phase = sqlc.arg(expected_phase)
  AND EXISTS (
      SELECT 1
      FROM loop_executions AS e
      WHERE e.id = loop_execution_terminal_commands.execution_id
        AND e.loop_run_id = loop_execution_terminal_commands.loop_run_id
        AND e.profile_id = sqlc.arg(profile_id)
        AND e.workspace_id = loop_execution_terminal_commands.workspace_id
        AND e.status = loop_execution_terminal_commands.source_status
        AND COALESCE(e.session_id, '') = loop_execution_terminal_commands.source_session_id
        AND COALESCE(e.claim_token_hash, '') = loop_execution_terminal_commands.source_claim_token_hash
        AND COALESCE(e.lease_until, '') = COALESCE(loop_execution_terminal_commands.source_lease_until, '')
  );

-- name: ConsumeLoopExecutionTerminalCommand :one
DELETE FROM loop_execution_terminal_commands
WHERE loop_execution_terminal_commands.command_id = sqlc.arg(command_id)
  AND loop_execution_terminal_commands.execution_id = sqlc.arg(execution_id)
  AND loop_execution_terminal_commands.loop_run_id = sqlc.arg(loop_run_id)
  AND loop_execution_terminal_commands.workspace_id = sqlc.arg(workspace_id)
  AND loop_execution_terminal_commands.phase = sqlc.arg(expected_phase)
  AND EXISTS (
      SELECT 1
      FROM loop_executions AS e
      WHERE e.id = loop_execution_terminal_commands.execution_id
        AND e.loop_run_id = loop_execution_terminal_commands.loop_run_id
        AND e.profile_id = sqlc.arg(profile_id)
        AND e.workspace_id = loop_execution_terminal_commands.workspace_id
        AND e.status = loop_execution_terminal_commands.source_status
        AND COALESCE(e.session_id, '') = loop_execution_terminal_commands.source_session_id
        AND COALESCE(e.claim_token_hash, '') = loop_execution_terminal_commands.source_claim_token_hash
        AND COALESCE(e.lease_until, '') = COALESCE(loop_execution_terminal_commands.source_lease_until, '')
  )
RETURNING
    command_id,
    execution_id,
    loop_run_id,
    workspace_id,
    kind,
    phase,
    source_status,
    source_session_id,
    source_claim_token_hash,
    source_lease_until,
    intent_json,
    actor_json,
    command_at,
    admitted_at,
    updated_at;
