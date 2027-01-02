-- name: ReserveTerminalRun :execrows
INSERT INTO terminal_records (
    terminal_id, run, workspace_id, profile_id, session_id, home_session_id, worktree_id,
    mode, title, shell, cols, rows, cwd, command, launch_json, not_runnable_reason,
    owner_kind, owner_ref, instance_id, state, started_at, seq_base, seq_limit, last_seq,
    restartable, ready_json, approved_digest, relaunch, relaunch_attempts, relaunch_first_at, lost_at
) SELECT sqlc.arg(terminal_id), sqlc.arg(run), sqlc.arg(workspace_id), sqlc.arg(profile_id), sqlc.arg(session_id), sqlc.arg(home_session_id), sqlc.arg(worktree_id), sqlc.arg(mode), sqlc.arg(title), sqlc.arg(shell), sqlc.arg(cols), sqlc.arg(rows), sqlc.arg(cwd), sqlc.arg(command), sqlc.arg(launch_json), sqlc.arg(not_runnable_reason), sqlc.arg(owner_kind), sqlc.arg(owner_ref), sqlc.arg(instance_id), 'launching', sqlc.arg(started_at), sqlc.arg(seq_base), sqlc.arg(seq_limit), sqlc.arg(last_seq),
    sqlc.arg(restartable), sqlc.arg(ready_json), sqlc.arg(approved_digest), sqlc.arg(relaunch),
    sqlc.arg(relaunch_attempts), sqlc.arg(relaunch_first_at), sqlc.arg(lost_at)
WHERE sqlc.arg(run) = 1 OR EXISTS (
    SELECT 1 FROM terminal_records WHERE terminal_id = sqlc.arg(terminal_id)
)
ON CONFLICT(terminal_id) DO UPDATE SET
    run = excluded.run, instance_id = excluded.instance_id, state = 'launching',
    seq_base = excluded.seq_base, seq_limit = excluded.seq_limit,
    started_at = excluded.started_at, pid = 0, process_started_at = '', kernel_token = '',
    ended_at = '', end_reason = '', relaunch_attempts = excluded.relaunch_attempts,
    relaunch_first_at = excluded.relaunch_first_at, relaunch = excluded.relaunch, relaunch_reason = '',
    lost_at = excluded.lost_at, approved_digest = excluded.approved_digest
WHERE terminal_records.state = 'ended' AND terminal_records.run + 1 = excluded.run
    AND terminal_records.workspace_id = excluded.workspace_id AND terminal_records.profile_id = excluded.profile_id
    AND terminal_records.seq_limit = excluded.seq_base AND terminal_records.restartable = excluded.restartable
    AND (excluded.relaunch <> 'starting' OR (terminal_records.relaunch = 'pending' AND terminal_records.restartable = 1));

-- name: ActivateTerminalRun :execrows
UPDATE terminal_records SET state = 'live', pid = ?, process_started_at = ?, kernel_token = ?
WHERE terminal_id = ? AND run = ? AND state = 'launching';

-- name: GrowTerminalSequence :execrows
UPDATE terminal_records SET seq_limit = sqlc.arg(new_limit)
WHERE terminal_id = sqlc.arg(terminal_id) AND run = sqlc.arg(run)
    AND state = 'live' AND seq_limit = sqlc.arg(old_limit);

-- name: FailTerminalStart :execrows
UPDATE terminal_records SET state = 'ended', end_reason = 'did_not_start', ended_at = sqlc.arg(ended_at),
    relaunch = CASE WHEN relaunch <> 'starting' THEN 'none'
        WHEN state = 'launching' AND CAST(sqlc.arg(process_started) AS INTEGER) THEN 'stopped'
        WHEN relaunch_attempts >= 3 THEN 'stopped' ELSE 'pending' END,
    relaunch_reason = CASE WHEN relaunch <> 'starting' THEN ''
        WHEN state = 'launching' AND CAST(sqlc.arg(process_started) AS INTEGER) THEN 'previous_process_uncertain'
        WHEN relaunch_attempts >= 3 THEN 'attempt_limit' ELSE '' END,
    output_run = CASE WHEN state = 'live' THEN run ELSE output_run END,
    output_state = CASE WHEN state = 'live' THEN 'not_saved' ELSE output_state END,
    output_clipped = CASE WHEN state = 'live' THEN 0 ELSE output_clipped END,
    output_tail = CASE WHEN state = 'live' THEN NULL ELSE output_tail END
WHERE terminal_id = sqlc.arg(terminal_id) AND run = sqlc.arg(run) AND state IN ('launching','live');

-- name: EndTerminalRuns :many
UPDATE terminal_records SET state = 'ended', end_reason = sqlc.arg(end_reason), ended_at = sqlc.arg(ended_at),
    output_state = CASE WHEN state = 'launching' AND run > 1 THEN output_state ELSE 'not_saved' END,
    output_run = CASE WHEN state = 'launching' AND run > 1 THEN output_run ELSE run END,
    output_tail = CASE WHEN state = 'launching' AND run > 1 THEN output_tail ELSE NULL END,
    output_clipped = CASE WHEN state = 'launching' AND run > 1 THEN output_clipped ELSE 0 END,
    relaunch_attempts = CASE WHEN relaunch = 'starting' THEN relaunch_attempts ELSE 0 END,
    relaunch_first_at = CASE WHEN relaunch = 'starting' THEN relaunch_first_at ELSE '' END,
    lost_at = CASE WHEN relaunch = 'starting' THEN lost_at WHEN restartable THEN sqlc.arg(ended_at) ELSE '' END,
    relaunch = CASE WHEN relaunch = 'starting' AND relaunch_attempts >= 3 THEN 'stopped'
        WHEN restartable THEN 'pending' ELSE 'none' END,
    relaunch_reason = CASE WHEN relaunch = 'starting' AND relaunch_attempts >= 3 THEN 'attempt_limit' ELSE '' END
WHERE state IN ('launching', 'live') AND (instance_id = sqlc.arg(instance_id) OR sqlc.arg(instance_id) = '')
RETURNING terminal_id, workspace_id, profile_id, run;

-- name: SaveTerminalOutputTail :execrows
UPDATE terminal_records SET output_run = run, output_tail = sqlc.arg(output_tail), output_clipped = sqlc.arg(output_clipped),
    output_state = sqlc.arg(output_state), last_seq = sqlc.arg(last_seq),
    cwd = CASE WHEN sqlc.arg(directory) = '' THEN cwd ELSE sqlc.arg(directory) END
WHERE terminal_id = sqlc.arg(terminal_id) AND run = sqlc.arg(run)
    AND state = 'ended' AND (output_run = run OR (restartable AND output_run < run));

-- name: ListEndedTerminalRecords :many
SELECT terminal_id, run, state, workspace_id, profile_id, session_id, home_session_id, worktree_id,
    mode, title, shell, cols, rows, cwd, command,
    CAST(CASE WHEN not_runnable_reason <> '' OR NOT json_valid(launch_json) THEN not_runnable_reason
        WHEN json_array_length(launch_json, '$.credentials') > 0 AND NOT EXISTS (
            SELECT 1 FROM sessions s WHERE s.id = terminal_records.session_id
              AND s.profile_id = terminal_records.profile_id AND s.workspace_id = terminal_records.workspace_id
              AND s.archived_at IS NULL AND (s.state <> 'stopped' OR s.stop_reason IN ('shutdown', 'agent_crashed')
                OR (s.stop_reason = 'user_canceled' AND trim(s.stop_actor) = 'daemon'
                    AND trim(s.stop_detail) = 'daemon stopped by user'))
              AND NOT EXISTS (SELECT 1 FROM session_replacements WHERE source_session_id = s.id)
        ) THEN 'credential_owner_unavailable' ELSE not_runnable_reason END AS TEXT) AS not_runnable_reason,
    owner_kind, owner_ref,
    instance_id, end_reason, pid, process_started_at, started_at, ended_at, kernel_token,
    seq_base, seq_limit, last_seq, output_state, output_run, output_clipped, restartable,
    ready_json, approved_digest, relaunch, relaunch_reason, relaunch_attempts, relaunch_first_at, lost_at,
    CAST(CASE WHEN json_valid(launch_json) THEN coalesce(json_extract(launch_json, '$.restartable_set'), 0)
        ELSE 0 END AS INTEGER) AS restartable_set
FROM terminal_records
WHERE (state = 'ended' OR (sqlc.arg(include_active) AND terminal_id = sqlc.arg(terminal_id)))
    AND (sqlc.arg(all_workspaces) OR terminal_records.workspace_id = sqlc.arg(workspace_id))
    AND (sqlc.arg(all_profiles) OR terminal_records.profile_id = sqlc.arg(profile_id))
    AND (sqlc.arg(terminal_id) = '' OR terminal_id = sqlc.arg(terminal_id))
ORDER BY ended_at DESC, terminal_id;

-- name: GetTerminalLaunch :one
SELECT launch_json FROM terminal_records WHERE terminal_id = ? AND run = ? AND state IN ('live','ended')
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

-- name: MarkTerminalRestartable :execrows
UPDATE terminal_records SET restartable = sqlc.arg(mark),
    launch_json = CASE WHEN (restartable OR sqlc.arg(mark)) AND json_valid(launch_json)
        THEN json_set(launch_json, '$.restartable_set', json('true')) ELSE launch_json END,
    relaunch = CASE WHEN sqlc.arg(mark) THEN relaunch ELSE 'none' END,
    relaunch_reason = CASE WHEN sqlc.arg(mark) THEN relaunch_reason ELSE '' END
WHERE terminal_id = sqlc.arg(terminal_id) AND run = sqlc.arg(run)
    AND workspace_id = sqlc.arg(workspace_id) AND profile_id = sqlc.arg(profile_id)
    AND state IN ('live','ended');

-- name: UpdateTerminalRelaunch :execrows
UPDATE terminal_records SET relaunch = sqlc.arg(relaunch), relaunch_reason = sqlc.arg(relaunch_reason)
WHERE terminal_id = sqlc.arg(terminal_id) AND run = sqlc.arg(run)
    AND workspace_id = sqlc.arg(workspace_id) AND profile_id = sqlc.arg(profile_id)
    AND restartable = 1 AND (
        (state = 'live' AND relaunch = 'starting'
            AND (sqlc.arg(relaunch) = 'ready' OR sqlc.arg(relaunch) = 'unconfirmed'))
        OR (state = 'ended' AND relaunch = 'pending' AND sqlc.arg(relaunch) = 'stopped')
    );

-- name: SettleInactiveTerminalRestarts :exec
UPDATE daemon_restart_items
SET outcome = 'ended', updated_at = sqlc.arg(stamp),
    reason = COALESCE((
        SELECT CASE
            WHEN t.relaunch = 'stopped' THEN substr(t.relaunch_reason, 1, instr(t.relaunch_reason || ':', ':') - 1)
            WHEN NOT t.restartable THEN 'disabled'
            ELSE '' END
        FROM terminal_records t WHERE t.terminal_id = daemon_restart_items.item_id
            AND t.workspace_id = daemon_restart_items.workspace_id AND t.profile_id = daemon_restart_items.profile_id
    ), '')
WHERE restart_id = sqlc.arg(restart_id) AND kind = 'terminal' AND outcome = 'pending'
    AND NOT EXISTS (
        SELECT 1 FROM terminal_records t WHERE t.terminal_id = daemon_restart_items.item_id
            AND t.workspace_id = daemon_restart_items.workspace_id AND t.profile_id = daemon_restart_items.profile_id
            AND t.relaunch IN ('pending', 'starting')
    );
