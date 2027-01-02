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

-- name: LatestRestartHeartbeat :one
SELECT last_seen_at FROM daemon_restarts ORDER BY rowid DESC LIMIT 1;

-- name: RestartRetained :one
SELECT EXISTS(SELECT 1 FROM daemon_restarts WHERE id = ?);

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

-- name: ProjectSessionInterruption :execrows
INSERT INTO session_interruptions (id, session_id, turn_id, restart_id, workspace_id, profile_id, interrupted_at, state, reason, question_id, updated_at)
SELECT sqlc.arg(id), s.id, sqlc.arg(turn_id), sqlc.arg(restart_id), s.workspace_id, s.profile_id,
       sqlc.arg(interrupted_at), sqlc.arg(state), sqlc.arg(reason), sqlc.arg(question_id), sqlc.arg(updated_at)
FROM sessions s WHERE s.id = sqlc.arg(session_id)
ON CONFLICT(session_id, turn_id) DO UPDATE SET
  state = excluded.state, reason = excluded.reason, updated_at = excluded.updated_at,
  restart_id = CASE WHEN session_interruptions.restart_id = '' THEN excluded.restart_id ELSE session_interruptions.restart_id END,
  question_id = excluded.question_id
WHERE session_interruptions.state IN ('held','asking','needs_you')
  AND (excluded.state <> 'held' OR session_interruptions.state = 'held');

-- name: AcknowledgeNewInterruption :exec
UPDATE sessions SET blocker_revision = blocker_revision + 1, attention_revision = attention_revision + 1,
 attention_changed_at = sqlc.arg(updated_at) WHERE id = sqlc.arg(session_id);

-- name: ResolveUncheckedInterruption :execrows
DELETE FROM session_interruptions WHERE session_interruptions.id = sqlc.arg(id) AND session_interruptions.state = 'unchecked'
AND EXISTS (SELECT 1 FROM sessions s WHERE s.id = session_interruptions.session_id
 AND s.state = sqlc.arg(session_state) AND s.stop_seq = sqlc.arg(stop_seq)
 AND COALESCE(s.stop_reason,'') = sqlc.arg(stop_reason) AND COALESCE(s.stop_actor,'') = sqlc.arg(stop_actor)
 AND COALESCE(s.stop_detail,'') = sqlc.arg(stop_detail));

-- name: ClaimSessionInterruption :execrows
UPDATE session_interruptions SET state = 'claimed', claimed_by = ?, input_id = ?, retry_at = '', updated_at = ?
WHERE session_interruptions.session_id = ? AND session_interruptions.id = ? AND session_interruptions.state IN ('held','needs_you','asking')
 AND EXISTS (SELECT 1 FROM sessions s WHERE s.id = session_interruptions.session_id AND s.archived_at IS NULL);

-- name: CloseSessionInterruption :exec
UPDATE session_interruptions SET state = 'closed', reason = 'superseded', updated_at = ?
WHERE session_id = ? AND id = ? AND state NOT IN ('continued','closed');

-- name: FinishInterruptionInput :one
UPDATE session_interruptions SET state = ?, reason = ?, updated_at = ?
WHERE session_id = ? AND input_id = ? AND state = 'claimed' RETURNING *;

-- name: LastSupersededInterruption :one
SELECT turn_id FROM session_interruptions WHERE session_id = ? AND state = 'closed' AND reason = 'superseded'
ORDER BY updated_at DESC LIMIT 1;

-- name: AttachRestartInterruptions :exec
UPDATE session_interruptions SET restart_id = sqlc.arg(restart_id),
 state = CASE WHEN state = 'held' AND sqlc.arg(pause_reason) <> '' THEN 'needs_you' ELSE state END,
 reason = CASE WHEN state = 'held' AND sqlc.arg(pause_reason) <> '' THEN sqlc.arg(pause_reason) ELSE reason END
WHERE restart_id = '' AND state IN ('held','asking','claimed','needs_you');

-- name: RecordRestartInterruptions :exec
INSERT INTO daemon_restart_items (restart_id,kind,item_id,session_id,workspace_id,profile_id,outcome,reason,updated_at)
SELECT restart_id, CASE WHEN question_id <> '' THEN 'question' ELSE 'turn' END, turn_id,session_id,workspace_id,profile_id,
 CASE WHEN state IN ('needs_you','asking') THEN 'needs_you' ELSE 'pending' END, reason,updated_at
 FROM session_interruptions WHERE session_interruptions.restart_id = ? AND state NOT IN ('continued','closed','unchecked')
 ON CONFLICT DO NOTHING;
