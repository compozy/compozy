-- name: UpsertToolProcessRecord :exec
INSERT INTO tool_processes (
  id, source, session_id, turn_id, tool_call_id, terminal_id, extension_name,
  hook_name, pid, process_group_id, command, args_json, cwd,
  started_at, started_by_pid, state, exit_code, error, created_at, updated_at, completed_at
) VALUES (
  sqlc.arg(id), sqlc.arg(source), sqlc.arg(session_id), sqlc.arg(turn_id),
  sqlc.arg(tool_call_id), sqlc.arg(terminal_id), sqlc.arg(extension_name),
  sqlc.arg(hook_name), sqlc.arg(pid), sqlc.arg(process_group_id),
  sqlc.arg(command), sqlc.arg(args_json), sqlc.arg(cwd), sqlc.narg(started_at),
  sqlc.arg(started_by_pid), sqlc.arg(state), sqlc.narg(exit_code), sqlc.arg(error),
  sqlc.arg(created_at), sqlc.arg(updated_at), sqlc.narg(completed_at)
)
ON CONFLICT(id) DO UPDATE SET
  source = excluded.source, session_id = excluded.session_id, turn_id = excluded.turn_id,
  tool_call_id = excluded.tool_call_id, terminal_id = excluded.terminal_id,
  extension_name = excluded.extension_name, hook_name = excluded.hook_name,
  process_group_id = excluded.process_group_id, command = excluded.command,
  args_json = excluded.args_json, cwd = excluded.cwd, started_at = excluded.started_at,
  started_by_pid = excluded.started_by_pid, state = excluded.state,
  exit_code = excluded.exit_code, error = excluded.error, updated_at = excluded.updated_at,
  completed_at = excluded.completed_at;

-- name: UpdateToolProcessRecordState :execrows
UPDATE tool_processes
SET state = sqlc.arg(state), exit_code = sqlc.narg(exit_code), error = sqlc.arg(error),
    updated_at = sqlc.arg(updated_at), completed_at = sqlc.narg(completed_at)
WHERE id = sqlc.arg(id);

-- name: HasFinishedToolProcessBefore :one
SELECT CAST(EXISTS(
  SELECT 1 FROM tool_processes
  WHERE tool_processes.state IN ('interrupted', 'completed', 'failed', 'stale')
    AND tool_processes.updated_at < sqlc.arg(cutoff)
) AS INTEGER);

-- name: DeleteFinishedToolProcessesBefore :execrows
DELETE FROM tool_processes WHERE id IN (
  SELECT p.id FROM tool_processes AS p
  WHERE p.state IN ('interrupted', 'completed', 'failed', 'stale')
    AND p.updated_at < sqlc.arg(cutoff)
  LIMIT sqlc.arg(batch_size)
);

-- name: DeleteFinishedToolProcessesBySession :exec
DELETE FROM tool_processes
WHERE session_id = sqlc.arg(session_id)
  AND state IN ('interrupted', 'completed', 'failed', 'stale');

-- name: DeleteFinishedToolProcessesByWorkspace :exec
DELETE FROM tool_processes
WHERE session_id IN (SELECT s.id FROM sessions AS s WHERE s.workspace_id = sqlc.arg(workspace_id))
  AND state IN ('interrupted', 'completed', 'failed', 'stale');
