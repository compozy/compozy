-- name: ReserveTerminalRun :execrows
INSERT INTO terminal_records (
    terminal_id, run, workspace_id, profile_id, session_id, home_session_id, worktree_id,
    mode, title, shell, cols, rows, cwd, command, launch_json, not_runnable_reason,
    owner_kind, owner_ref, instance_id, state, started_at, seq_base, seq_limit, last_seq
) SELECT sqlc.arg(terminal_id), sqlc.arg(run), sqlc.arg(workspace_id), sqlc.arg(profile_id), sqlc.arg(session_id), sqlc.arg(home_session_id), sqlc.arg(worktree_id), sqlc.arg(mode), sqlc.arg(title), sqlc.arg(shell), sqlc.arg(cols), sqlc.arg(rows), sqlc.arg(cwd), sqlc.arg(command), sqlc.arg(launch_json), sqlc.arg(not_runnable_reason), sqlc.arg(owner_kind), sqlc.arg(owner_ref), sqlc.arg(instance_id), 'launching', sqlc.arg(started_at), sqlc.arg(seq_base), sqlc.arg(seq_limit), sqlc.arg(last_seq)
WHERE sqlc.arg(run) = 1 OR EXISTS (
    SELECT 1 FROM terminal_records WHERE terminal_id = sqlc.arg(terminal_id)
)
ON CONFLICT(terminal_id) DO UPDATE SET
    run = excluded.run, instance_id = excluded.instance_id, state = 'launching',
    seq_base = excluded.seq_base, seq_limit = excluded.seq_limit,
    started_at = excluded.started_at, pid = 0, process_started_at = '', kernel_token = '',
    ended_at = '', end_reason = '', relaunch_attempts = 0, relaunch_first_at = '', relaunch = 'none', relaunch_reason = ''
WHERE terminal_records.state = 'ended' AND terminal_records.run + 1 = excluded.run
    AND terminal_records.workspace_id = excluded.workspace_id AND terminal_records.profile_id = excluded.profile_id
    AND terminal_records.seq_limit = excluded.seq_base;

-- name: ActivateTerminalRun :execrows
UPDATE terminal_records SET state = 'live', pid = ?, process_started_at = ?, kernel_token = ?
WHERE terminal_id = ? AND run = ? AND state = 'launching';

-- name: GrowTerminalSequence :execrows
UPDATE terminal_records SET seq_limit = sqlc.arg(new_limit)
WHERE terminal_id = sqlc.arg(terminal_id) AND run = sqlc.arg(run)
    AND state = 'live' AND seq_limit = sqlc.arg(old_limit);

-- name: FailTerminalStart :execrows
UPDATE terminal_records SET state = 'ended', end_reason = 'did_not_start', ended_at = ?
WHERE terminal_id = ? AND run = ? AND state IN ('launching','live');

-- name: EndTerminalRuns :many
UPDATE terminal_records SET state = 'ended', end_reason = ?, ended_at = ?, output_state = 'not_saved',
    output_run = run, output_tail = NULL, output_clipped = 0,
    relaunch = CASE WHEN restartable THEN 'pending' ELSE 'none' END
WHERE state IN ('launching', 'live') AND (instance_id = sqlc.arg(instance_id) OR sqlc.arg(instance_id) = '')
RETURNING terminal_id, workspace_id, profile_id, run;

-- name: SaveTerminalOutputTail :execrows
UPDATE terminal_records SET output_tail = sqlc.arg(output_tail), output_clipped = sqlc.arg(output_clipped),
    output_state = sqlc.arg(output_state), last_seq = sqlc.arg(last_seq),
    cwd = CASE WHEN sqlc.arg(directory) = '' THEN cwd ELSE sqlc.arg(directory) END
WHERE terminal_id = sqlc.arg(terminal_id) AND run = sqlc.arg(run)
    AND state = 'ended' AND output_run = run;

-- name: ListEndedTerminalRecords :many
SELECT terminal_id, run, state, workspace_id, profile_id, session_id, home_session_id, worktree_id,
    mode, title, shell, cols, rows, cwd, command, not_runnable_reason, owner_kind, owner_ref,
    instance_id, end_reason, pid, process_started_at, started_at, ended_at, kernel_token,
    seq_base, seq_limit, last_seq, output_state, output_run, output_clipped, restartable
FROM terminal_records
WHERE (state = 'ended' OR (sqlc.arg(include_active) AND terminal_id = sqlc.arg(terminal_id)))
    AND (sqlc.arg(all_workspaces) OR workspace_id = sqlc.arg(workspace_id))
    AND (sqlc.arg(all_profiles) OR profile_id = sqlc.arg(profile_id))
    AND (sqlc.arg(terminal_id) = '' OR terminal_id = sqlc.arg(terminal_id))
ORDER BY ended_at DESC, terminal_id;

-- name: GetTerminalLaunch :one
SELECT launch_json FROM terminal_records WHERE terminal_id = ? AND run = ? AND state = 'ended'
    AND workspace_id = ? AND profile_id = ?;

-- name: ReadTerminalOutput :one
SELECT output_tail, output_clipped, last_seq, output_state FROM terminal_records
WHERE terminal_id = ? AND output_run = ? AND workspace_id = ? AND profile_id = ?;

-- name: DeleteTerminalRecord :execrows
DELETE FROM terminal_records WHERE terminal_id = ? AND run = ? AND workspace_id = ? AND profile_id = ?
    AND state = sqlc.arg(expected_state);

-- name: PruneTerminalRecords :many
DELETE FROM terminal_records WHERE terminal_records.state = 'ended'
AND (terminal_records.ended_at <= sqlc.arg(cutoff) OR terminal_records.terminal_id IN (
    SELECT ranked.id FROM (
        SELECT r.terminal_id AS id, row_number() OVER (
            PARTITION BY r.workspace_id ORDER BY r.ended_at DESC, r.terminal_id DESC
        ) AS position FROM terminal_records AS r WHERE r.state = 'ended'
    ) AS ranked WHERE position > 200
)) RETURNING terminal_id, workspace_id, profile_id, run;
