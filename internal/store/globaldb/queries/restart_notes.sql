-- name: StageTerminalRestartNotes :exec
-- The next boot supplies the restart ID. Capture references before terminal retention can remove the records.
INSERT INTO session_restart_notes(session_id, restart_id, items_json, state, updated_at)
SELECT t.session_id, '', json_object('terminals', json_group_array(json_object(
    'kind', 'terminal', 'id', t.terminal_id, 'run', t.run,
    'monitors', json((SELECT json_group_array(m.id) FROM session_monitors m
        WHERE m.session_id = t.session_id AND m.workspace_id = t.workspace_id AND m.profile_id = t.profile_id
        AND m.computer_id = '' AND m.kind = 'terminal' AND m.terminal_id = t.terminal_id AND m.terminal_run = t.run
        AND (m.status = 'active' OR (m.status = 'delivering' AND m.reason = 'daemon_restarted'))))
))), 'pending', sqlc.arg(stamp)
FROM terminal_records t JOIN sessions s ON s.id = t.session_id AND s.profile_id = t.profile_id AND s.workspace_id = t.workspace_id
WHERE t.state IN ('launching','live') AND t.owner_kind = 'session' AND t.owner_ref = t.session_id
    AND (t.instance_id = sqlc.arg(instance_id) OR sqlc.arg(instance_id) = '')
GROUP BY t.session_id
ON CONFLICT(session_id, restart_id) DO UPDATE SET
    items_json = json_patch(session_restart_notes.items_json, excluded.items_json);

-- name: PromoteRestartNotes :exec
UPDATE session_restart_notes SET restart_id = sqlc.arg(restart_id), updated_at = sqlc.arg(stamp),
    items_json = json_set(items_json, '$.at', CAST(sqlc.arg(stamp) AS TEXT))
WHERE restart_id = '';

-- name: AddRestartNoteItem :execrows
INSERT INTO session_restart_notes(session_id, restart_id, items_json, state, updated_at)
SELECT s.id, sqlc.arg(restart_id), json_object('at', CAST(sqlc.arg(stamp) AS TEXT),
    'items', json_array(json(CAST(sqlc.arg(item) AS TEXT)))), 'pending', sqlc.arg(stamp)
FROM sessions s WHERE s.id = sqlc.arg(session_id)
ON CONFLICT(session_id, restart_id) DO UPDATE SET
    items_json = json_insert(json_insert(session_restart_notes.items_json, '$.items', json_array()), '$.items[#]', json_extract(excluded.items_json, '$.items[0]'))
WHERE session_restart_notes.state = 'pending' AND NOT EXISTS (
    SELECT 1 FROM json_each(session_restart_notes.items_json, '$.items') j WHERE j.value = json_extract(excluded.items_json, '$.items[0]')
);

-- name: AttachedRestartTurns :many
SELECT DISTINCT session_id, turn_id FROM session_restart_notes WHERE state = 'attached';

-- name: HasPendingRestartNotes :one
SELECT EXISTS(SELECT 1 FROM session_restart_notes
WHERE session_id = ? AND state = 'pending' AND restart_id <> '');

-- name: AttachRestartNotes :many
UPDATE session_restart_notes SET state = 'attached', turn_id = ?, updated_at = ?
WHERE session_id = ? AND state = 'pending' AND restart_id <> ''
RETURNING items_json;

-- name: SettleRestartNotes :exec
UPDATE session_restart_notes SET state = sqlc.arg(state), updated_at = sqlc.arg(stamp),
    turn_id = CASE WHEN sqlc.arg(state) = 'pending' THEN '' ELSE turn_id END
WHERE session_id = sqlc.arg(session_id) AND turn_id = sqlc.arg(turn_id) AND state = 'attached';

-- name: RestartNoteTerminal :one
SELECT t.run, t.state, t.command, t.cwd, t.output_state, t.not_runnable_reason, t.relaunch, t.relaunch_reason, t.ready_json
FROM terminal_records t JOIN sessions s ON s.id = t.session_id AND s.profile_id = t.profile_id AND s.workspace_id = t.workspace_id
WHERE t.session_id = ? AND t.terminal_id = ? AND t.owner_kind = 'session' AND t.owner_ref = t.session_id;

-- name: PruneDeliveredRestartNotes :exec
DELETE FROM session_restart_notes WHERE state = 'delivered' AND NOT EXISTS (
    SELECT 1 FROM daemon_restarts r WHERE r.id = session_restart_notes.restart_id
);

-- name: RestartNotePermission :one
SELECT title FROM session_pending_interactions WHERE session_id = ? AND interaction_id = ? AND kind = 'permission';
