-- name: GetHeartbeatAuthorityApproval :one
SELECT sha256 FROM heartbeat_authority_approvals WHERE profile_id = ? AND definition_dir = ?;

-- name: ApproveHeartbeatAuthority :exec
INSERT INTO heartbeat_authority_approvals(profile_id,definition_dir,sha256,approved_at,approved_via) VALUES (?,?,?,?,?)
ON CONFLICT(profile_id,definition_dir) DO UPDATE SET sha256=excluded.sha256,approved_at=excluded.approved_at,approved_via=excluded.approved_via;

-- name: RevokeHeartbeatAuthority :exec
DELETE FROM heartbeat_authority_approvals WHERE profile_id = ? AND definition_dir = ?;

-- name: CountCheckInToolCalls :one
SELECT count(*) AS total, CAST(coalesce(sum(CASE WHEN access='write' AND decision='allowed' THEN 1 ELSE 0 END),0) AS INTEGER) AS writes FROM agent_instance_check_tool_calls WHERE occurrence_id = ?;

-- name: InsertCheckInToolCall :exec
INSERT INTO agent_instance_check_tool_calls(instance_id,occurrence_id,seq,tool_id,backend,mcp_server,access,decision,deny_reason,outcome,effect,args_preview,matched_read_ids,input_digest,created_at,updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?);

-- name: FinishCheckInToolCall :exec
UPDATE agent_instance_check_tool_calls SET outcome=?,effect=CASE WHEN access='read' THEN 'none' ELSE ? END,error_code=?,duration_ms=?,updated_at=? WHERE occurrence_id=? AND seq=? AND outcome='running';

-- name: OrphanCheckInToolCalls :exec
UPDATE agent_instance_check_tool_calls SET outcome='unknown',effect=CASE WHEN access='read' THEN 'none' ELSE 'maybe' END,updated_at=? WHERE occurrence_id=? AND outcome='running';

-- name: ListCheckInToolCalls :many
SELECT * FROM agent_instance_check_tool_calls WHERE instance_id=? AND occurrence_id=? ORDER BY seq;

-- name: CheckInToolCallSummary :one
SELECT count(*) AS total,CAST(coalesce(sum(CASE WHEN access='write' AND decision='allowed' AND effect='done' THEN 1 ELSE 0 END),0) AS INTEGER) AS writes_done,CAST(coalesce(sum(CASE WHEN access='write' AND decision='allowed' AND effect='maybe' THEN 1 ELSE 0 END),0) AS INTEGER) AS writes_maybe,CAST(coalesce(sum(CASE WHEN decision='denied' THEN 1 ELSE 0 END),0) AS INTEGER) AS denied,
 count(*) FILTER (WHERE decision='allowed' AND (outcome='error' OR (access='read' AND outcome IN ('cancelled','unknown','running')))) AS errors FROM agent_instance_check_tool_calls WHERE occurrence_id=?;

-- name: SweepCheckInToolCalls :exec
DELETE FROM agent_instance_check_tool_calls WHERE created_at < ?;

-- name: GetInstanceCheckInOccurrence :one
SELECT id,result,reason,detail,created_at,occurrence_id,tools_status,read_status,unsatisfied_reads,read_evidence FROM agent_heartbeat_wake_events WHERE instance_id=? AND occurrence_id=? ORDER BY created_at DESC,id DESC LIMIT 1;

-- name: MarkHeartbeatAuthorityNotice :execrows
INSERT INTO heartbeat_authority_approvals(profile_id,definition_dir,sha256,approved_at,approved_via,notified_sha256) VALUES (sqlc.arg(profile_id),sqlc.arg(definition_dir),'','','http',sqlc.arg(notified_sha256))
ON CONFLICT(profile_id,definition_dir) DO UPDATE SET notified_sha256=excluded.notified_sha256 WHERE heartbeat_authority_approvals.notified_sha256<>excluded.notified_sha256;

-- name: GetCheckInSessionBinding :one
SELECT w.instance_id, w.occurrence_id, CAST(COALESCE((
 SELECT CASE WHEN e.action_id <> '' THEN 'linked_check' ELSE e.delivery_mode END FROM agent_instance_events e WHERE e.instance_id=w.instance_id AND e.occurrence_id=w.occurrence_id
 AND e.source_kind='job' AND e.consumed_at IS NULL LIMIT 1), 'run') AS TEXT) AS mode
FROM sessions AS s
JOIN agent_instance_wake_state AS w ON w.instance_id = s.instance_id
WHERE s.id = sqlc.arg(session_id) AND w.triage_session_id = s.id AND w.occurrence_id <> ''
UNION ALL
SELECT w.instance_id, w.occurrence_id, CAST(COALESCE((
 SELECT CASE WHEN e.action_id <> '' THEN 'linked_check' ELSE e.delivery_mode END FROM agent_instance_events e WHERE e.instance_id=w.instance_id AND e.occurrence_id=w.occurrence_id
 AND e.source_kind='job' AND e.consumed_at IS NULL LIMIT 1), 'run') AS TEXT) AS mode
FROM agent_instance_wake_state AS w
WHERE w.triage_session_id = sqlc.arg(session_id) AND w.occurrence_id <> ''
UNION ALL
SELECT p.instance_id, p.occurrence_id, 'read_preview' AS mode FROM agent_instance_check_previews p
WHERE p.triage_session_id=sqlc.arg(session_id) AND p.triage_session_id<>'' AND p.state='running'
LIMIT 1;

-- name: GetBoundRequiredReads :one
SELECT e.required_reads FROM agent_instance_events e
WHERE e.instance_id=sqlc.arg(instance_id) AND e.occurrence_id=CAST(sqlc.arg(occurrence) AS TEXT)
 AND source_kind='job' AND consumed_at IS NULL
UNION ALL
SELECT p.required_reads FROM agent_instance_check_previews p
WHERE p.instance_id=sqlc.arg(instance_id) AND p.occurrence_id=CAST(sqlc.arg(occurrence) AS TEXT) AND state='running'
LIMIT 1;

-- name: PreviousJobReadFailure :one
SELECT last_occurrence_id FROM agent_instance_job_read_status
WHERE instance_id=? AND job_id=? AND last_read_status='incomplete_read'
AND json_extract(unsatisfied_reads,'$[0].observed')=1;

-- name: PreviousInstanceReadFailure :one
SELECT prior.occurrence_id FROM (
 SELECT w.occurrence_id, w.read_status, w.unsatisfied_reads
 FROM agent_heartbeat_wake_events w
 WHERE w.instance_id=sqlc.arg(instance_id) AND w.result<>'skipped'
 AND NOT EXISTS (SELECT 1 FROM agent_instance_job_read_status j
  WHERE j.instance_id=w.instance_id AND j.last_occurrence_id=w.occurrence_id)
 AND NOT EXISTS (SELECT 1 FROM agent_instance_events e
  WHERE e.instance_id=w.instance_id AND e.source_kind='job' AND e.occurrence_id=w.occurrence_id)
 ORDER BY w.created_at DESC,w.id DESC LIMIT 1
) prior
WHERE prior.read_status='incomplete_read' AND json_extract(prior.unsatisfied_reads,'$[0].observed')=1;
