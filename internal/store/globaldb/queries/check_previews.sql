-- name: CheckPreviewGate :one
SELECT CAST(CASE
 WHEN i.pause_reason IN ('daily_budget','daily_budget_recovery') OR EXISTS (
  SELECT 1 FROM agent_instance_daily_budget_recovery b WHERE b.instance_id=i.id AND b.latched=1
 ) THEN 'daily_budget_paused'
 WHEN i.state='paused' AND (CAST(sqlc.arg(operator) AS INTEGER)=0 OR i.pause_reason NOT IN ('manual','unattended','fatigue')) THEN 'instance_paused'
 WHEN i.checks_enabled=0 OR i.state='starting' THEN 'heartbeat_disabled'
 WHEN EXISTS (SELECT 1 FROM agent_instance_wake_state w WHERE w.instance_id=i.id AND w.occurrence_id<>'')
   OR EXISTS (SELECT 1 FROM agent_instance_check_previews p WHERE p.instance_id=i.id AND p.state='running')
   OR (SELECT count(*) FROM agent_instance_wake_state WHERE occurrence_id<>'')
      + (SELECT count(*) FROM agent_instance_check_previews WHERE state='running') >= CAST(sqlc.arg(max_concurrent) AS INTEGER)
 THEN 'no_slot' ELSE '' END AS TEXT) AS gate
FROM agent_instances i WHERE i.id=sqlc.arg(instance_id) AND i.archived_at IS NULL;

-- name: InsertCheckPreview :exec
INSERT INTO agent_instance_check_previews(occurrence_id, instance_id, state, required_reads, created_at, expires_at)
VALUES (?, ?, 'running', ?, ?, ?);

-- name: BindCheckPreviewSession :execrows
UPDATE agent_instance_check_previews SET triage_session_id=sqlc.arg(session_id)
WHERE instance_id=sqlc.arg(instance_id) AND occurrence_id=sqlc.arg(occurrence_id) AND state='running'
AND triage_session_id IN ('', sqlc.arg(session_id));

-- name: CompleteCheckPreview :exec
UPDATE agent_instance_check_previews SET state='finished', result=?, reason=?, read_status=?, unsatisfied_reads=?,
 read_evidence=?, preview_proposals=?, preview_summary=?
WHERE instance_id=? AND occurrence_id=? AND state='running';

-- name: GetCheckPreview :one
SELECT * FROM agent_instance_check_previews WHERE instance_id=? AND occurrence_id=?;

-- name: ListRunningCheckPreviews :many
SELECT * FROM agent_instance_check_previews WHERE state='running' ORDER BY occurrence_id;

-- name: SweepExpiredCheckPreviews :exec
DELETE FROM agent_instance_check_previews WHERE occurrence_id IN (
 SELECT p.occurrence_id FROM agent_instance_check_previews p WHERE p.state='finished' AND p.expires_at<=sqlc.arg(now)
 ORDER BY p.expires_at, p.occurrence_id LIMIT sqlc.arg(page_limit)
);

-- name: GetLatestTriageReason :one
SELECT reason FROM agent_heartbeat_wake_events
WHERE instance_id=? AND result <> 'skipped' ORDER BY created_at DESC,id DESC LIMIT 1;

-- name: CountScopedReadPreviews :many
SELECT p.read_status, count(*) AS count FROM agent_instance_check_previews p
JOIN agent_instances i ON i.id=p.instance_id
WHERE i.profile_id=sqlc.arg(profile_id) AND i.workspace_id=sqlc.arg(workspace_id) AND p.state='finished'
GROUP BY p.read_status;

-- name: CountScopedIncompleteReads :one
SELECT count(*) FROM agent_heartbeat_wake_events e
JOIN agent_instances i ON i.id=e.instance_id
WHERE i.profile_id=sqlc.arg(profile_id) AND i.workspace_id=sqlc.arg(workspace_id) AND e.read_status='incomplete_read';

-- name: CountScopedRepeatStops :one
SELECT count(*) FROM agent_instance_reports r
JOIN agent_instances i ON i.id=r.instance_id
WHERE i.profile_id=sqlc.arg(profile_id) AND i.workspace_id=sqlc.arg(workspace_id)
  AND r.kind='repeat_stopped';
