-- name: GetProposalPick :one
SELECT p.*, COALESCE(q.status,'failed') AS queue_status FROM agent_instance_proposal_picks p
LEFT JOIN session_input_queue q ON q.id=p.queue_entry_id WHERE p.report_id=? AND p.proposal_index=?;

-- name: ListProposalPicks :many
SELECT p.*, COALESCE(q.status,'failed') AS queue_status FROM agent_instance_proposal_picks p
LEFT JOIN session_input_queue q ON q.id=p.queue_entry_id WHERE p.report_id=? ORDER BY p.proposal_index;

-- name: InsertProposalPick :exec
INSERT INTO agent_instance_proposal_picks(report_id,proposal_index,instance_id,action_id,actor,target_session_id,queue_entry_id,picked_at,event_id)
VALUES(?,?,?,?,?,?,?,?,?);

-- name: CountAutoPicks :one
SELECT COUNT(*) FROM agent_instance_proposal_picks WHERE instance_id=? AND actor='auto_accept' AND picked_at>?;

-- name: GetInstanceReportForPick :one
SELECT * FROM agent_instance_reports WHERE id=? AND instance_id=?;

-- name: GetAutoPickForEntry :one
SELECT * FROM agent_instance_proposal_picks
WHERE queue_entry_id = CAST(sqlc.arg(entry_id) AS TEXT) AND actor = 'auto_accept';

-- name: HasLinkedPick :one
SELECT count(*) FROM agent_instance_proposal_picks WHERE event_id = ? AND event_id <> '';

-- name: CountEarlierAutoPicks :one
SELECT COUNT(*) FROM agent_instance_proposal_picks p
JOIN agent_instance_proposal_picks current_pick ON current_pick.queue_entry_id = CAST(sqlc.arg(entry_id) AS TEXT)
WHERE p.instance_id = current_pick.instance_id AND p.actor = 'auto_accept'
 AND p.picked_at > sqlc.arg(since)
 AND (p.picked_at < current_pick.picked_at OR
 (p.picked_at = current_pick.picked_at AND p.rowid < current_pick.rowid));

-- name: RecordLinkedActionDecision :exec
UPDATE automation_runs
SET metadata_json = json_patch(metadata_json, CAST(sqlc.arg(decision) AS TEXT))
WHERE id = sqlc.arg(run_id) AND job_id = CAST(sqlc.arg(job_id) AS TEXT)
 AND json_extract(metadata_json, '$.action_id') = CAST(sqlc.arg(action_id) AS TEXT);

-- name: CancelRefusedAutoPick :execrows
UPDATE session_input_queue SET status = 'canceled', canceled_at = sqlc.arg(canceled_at), updated_at = sqlc.arg(updated_at)
WHERE id = sqlc.arg(id) AND owner_kind = 'synthetic' AND status IN ('queued','dispatching')
 AND EXISTS (SELECT 1 FROM agent_instance_proposal_picks p
 WHERE p.queue_entry_id = session_input_queue.id AND p.actor = 'auto_accept');

-- name: ListQueuedAutoPicks :many
SELECT p.* FROM agent_instance_proposal_picks p JOIN session_input_queue q ON p.queue_entry_id = q.id
WHERE p.instance_id = ? AND p.actor = 'auto_accept' AND q.status = 'queued' AND q.owner_kind = 'synthetic';
