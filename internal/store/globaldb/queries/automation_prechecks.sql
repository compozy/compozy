-- name: GetAutomationPosition :one
SELECT * FROM automation_prechecks WHERE owner_kind = ? AND owner_id = ?;

-- name: SaveAutomationPosition :exec
INSERT INTO automation_prechecks (owner_kind, owner_id, change_key, ref_digest, generation, state,
 pending_state, pending_items_json, pending_run_id, pending_receipt, last_checked_at, last_changed_at,
 failure_streak, last_error_code, next_check_at)
VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(owner_kind,owner_id) DO UPDATE SET
 change_key=excluded.change_key, ref_digest=excluded.ref_digest, generation=excluded.generation,
 state=excluded.state, pending_state=excluded.pending_state, pending_items_json=excluded.pending_items_json,
 pending_run_id=excluded.pending_run_id, pending_receipt=excluded.pending_receipt,
 last_checked_at=excluded.last_checked_at, last_changed_at=excluded.last_changed_at,
 failure_streak=excluded.failure_streak, last_error_code=excluded.last_error_code, next_check_at=excluded.next_check_at;

-- name: RecoverAutomationHandover :execrows
UPDATE automation_runs SET status = CASE WHEN loop_run_id IS NOT NULL THEN 'delegated' ELSE 'completed' END,
 ended_at = sqlc.arg(now)
WHERE id = sqlc.arg(id) AND status IN ('scheduled','running')
 AND (loop_run_id IS NOT NULL OR json_extract(metadata_json,'$.instance_event_id') <> '');

-- name: ClearAutomationEffects :exec
DELETE FROM automation_change_effects WHERE job_id = ? AND change_key = ?;

-- name: ListAutomationEffects :many
SELECT tool_id,target,at FROM automation_change_effects
WHERE job_id = ? AND change_key = ? AND state = 'confirmed' ORDER BY at,effect_digest;

-- name: SaveAutomationDiscard :exec
INSERT INTO automation_discarded_events
(id,trigger_id,job_id,delivery_id,rule_index,title,summary,content_digest,routing_json,payload,at)
VALUES (?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(job_id,trigger_id,delivery_id) DO NOTHING;

-- name: TrimAutomationDiscards :exec
DELETE FROM automation_discarded_events WHERE id IN (
 SELECT d.id FROM automation_discarded_events d WHERE d.job_id=sqlc.arg(job_id) AND d.trigger_id=sqlc.arg(trigger_id) ORDER BY d.at DESC,d.id DESC LIMIT -1 OFFSET 50
);

-- name: ExpireAutomationDiscards :exec
DELETE FROM automation_discarded_events WHERE at < ?;

-- name: GetAutomationDiscard :one
SELECT * FROM automation_discarded_events WHERE id=? AND at>=?;

-- name: ListAutomationDiscards :many
SELECT id,job_id,trigger_id,rule_index,title,summary,routing_json,replay_run_id,at FROM automation_discarded_events
WHERE job_id=? AND trigger_id=? AND at>=? ORDER BY at DESC,id DESC LIMIT 50;

-- name: AssignAutomationReplay :execrows
UPDATE automation_discarded_events SET replay_run_id=? WHERE id=? AND replay_run_id='';

-- name: ActiveAutomationChange :one
SELECT p.owner_id, p.change_key, p.pending_run_id, r.attempt FROM automation_prechecks p
JOIN automation_runs r ON r.id=p.pending_run_id AND r.job_id=p.owner_id
WHERE p.owner_kind='job' AND p.change_key<>'' AND r.status='running' AND r.session_id=sqlc.arg(session_id)
 AND (r.queue_session_id IS NULL OR r.turn_id=sqlc.arg(turn_id)) LIMIT 1;

-- name: GetAutomationEffect :one
SELECT * FROM automation_change_effects WHERE job_id=? AND change_key=? AND effect_digest=?;

-- name: ClaimAutomationReceipt :execrows
UPDATE automation_change_effects SET run_id=?,attempt=?
WHERE job_id=? AND change_key=? AND effect_digest=? AND state='confirmed';

-- name: SendAutomationEffect :exec
INSERT INTO automation_change_effects (job_id,change_key,effect_digest,run_id,tool_id,target,state,at,attempt)
VALUES (?,?,?,?,?,?,'sent',?,?);

-- name: ConfirmAutomationEffect :execrows
UPDATE automation_change_effects SET state='confirmed',result_json=?,at=?
WHERE job_id=? AND change_key=? AND effect_digest=? AND run_id=? AND attempt=? AND state='sent';

-- name: PreviousAutomationFire :one
SELECT id,status,metadata_json,scheduled_at FROM automation_runs
WHERE job_id=sqlc.arg(job_id) AND id<>sqlc.arg(id) AND
 COALESCE(scheduled_at,started_at)<=sqlc.arg(before_at)
ORDER BY COALESCE(scheduled_at,started_at) DESC, rowid DESC LIMIT 1;

-- name: RemoveQuietAutomationFire :exec
DELETE FROM automation_runs WHERE id=? AND status='canceled';

-- name: CountFailingAutomationPrechecks :one
SELECT COUNT(*) FROM automation_prechecks WHERE failure_streak > 0;
