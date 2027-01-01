-- name: OpenDaemonRestart :exec
INSERT INTO daemon_restarts (id, kind, cause, from_version, to_version, stopped_at, ready_at, last_seen_at, live_terminals)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(id) DO NOTHING;

-- name: PutDaemonRestartItem :exec
INSERT INTO daemon_restart_items (restart_id, kind, item_id, session_id, workspace_id, profile_id, outcome, reason, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(restart_id, kind, item_id) DO UPDATE SET
    outcome = excluded.outcome, reason = excluded.reason, updated_at = excluded.updated_at
WHERE daemon_restart_items.updated_at <= excluded.updated_at
  AND (daemon_restart_items.outcome = 'pending' OR excluded.outcome <> 'pending');

-- name: CountDaemonRestartItems :many
SELECT outcome, count(*) AS total FROM daemon_restart_items WHERE restart_id = ? GROUP BY outcome;

-- name: SettleDaemonRestart :execrows
UPDATE daemon_restarts SET settled_at = ?
WHERE id = ? AND settled_at = ''
  AND NOT EXISTS (SELECT 1 FROM daemon_restart_items WHERE restart_id = daemon_restarts.id AND outcome = 'pending');

-- name: MarkDaemonRestartReady :exec
UPDATE daemon_restarts SET ready_at = ? WHERE id = ? AND ready_at = '';

-- name: TouchDaemonRestart :exec
UPDATE daemon_restarts SET last_seen_at = ? WHERE id = ?;

-- name: PruneDaemonRestarts :exec
DELETE FROM daemon_restarts WHERE rowid IN (SELECT rowid FROM daemon_restarts ORDER BY rowid DESC LIMIT -1 OFFSET 50);

-- name: PruneSettledInterruptions :exec
DELETE FROM session_interruptions WHERE state IN ('continued','closed') AND updated_at < ?;

-- name: GetOpenSessionInterruption :one
SELECT * FROM session_interruptions WHERE session_id = ? AND state NOT IN ('continued','closed');

-- name: GetSessionInterruption :one
SELECT * FROM session_interruptions WHERE session_id = ? AND id = ?;

-- name: ListUncheckedInterruptions :many
SELECT * FROM session_interruptions WHERE state = 'unchecked' ORDER BY updated_at, session_id LIMIT 50;
