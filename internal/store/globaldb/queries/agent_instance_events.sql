-- name: ListPendingAgentInstanceEvents :many
SELECT e.*, CAST(coalesce(json_extract(r.metadata_json, '$.instance_event_instruction'), t.prompt, '') AS TEXT) AS instruction,
CAST(coalesce(json_extract(r.metadata_json, '$.instance_event_trigger_name'), t.name, '') AS TEXT) AS trigger_name, CAST(coalesce(json_extract(r.metadata_json, '$.instance_event_event'), t.event, '') AS TEXT) AS event
FROM agent_instance_events e LEFT JOIN automation_triggers t ON t.id = e.trigger_id
LEFT JOIN automation_runs r ON r.id = e.run_id
WHERE e.instance_id = ? AND e.consumed_at IS NULL AND e.source_kind = 'trigger'
ORDER BY e.received_at, e.id LIMIT 20;

-- name: ListPendingScheduledEvent :many
SELECT e.*, CAST(coalesce(json_extract(r.metadata_json, '$.instance_event_instruction'), t.prompt, '') AS TEXT) AS instruction,
CAST(coalesce(json_extract(r.metadata_json, '$.instance_event_trigger_name'), t.name, '') AS TEXT) AS trigger_name, CAST(coalesce(json_extract(r.metadata_json, '$.instance_event_event'), t.event, '') AS TEXT) AS event
FROM agent_instance_events e LEFT JOIN automation_triggers t ON t.id = e.trigger_id
LEFT JOIN automation_runs r ON r.id = e.run_id
WHERE e.instance_id = ? AND e.consumed_at IS NULL AND e.source_kind = 'job' AND e.attempt_count < 3
ORDER BY e.received_at, e.id LIMIT 1;

-- name: ListPendingQuietOverrideEvents :many
SELECT e.*, CAST(coalesce(json_extract(r.metadata_json, '$.instance_event_instruction'), t.prompt, '') AS TEXT) AS instruction,
CAST(coalesce(json_extract(r.metadata_json, '$.instance_event_trigger_name'), t.name, '') AS TEXT) AS trigger_name, CAST(coalesce(json_extract(r.metadata_json, '$.instance_event_event'), t.event, '') AS TEXT) AS event
FROM agent_instance_events e LEFT JOIN automation_triggers t ON t.id = e.trigger_id
LEFT JOIN automation_runs r ON r.id = e.run_id
WHERE e.instance_id = ? AND e.consumed_at IS NULL AND e.respect_quiet_window = 0 AND e.source_kind = 'job' AND e.attempt_count < 3
ORDER BY e.received_at, e.id LIMIT 1;

-- name: RecordInstanceEventBatch :execrows
UPDATE agent_instance_events SET occurrence_id = sqlc.arg(occurrence_id),
 attempt_count = attempt_count + CASE WHEN source_kind = 'job' THEN 1 ELSE 0 END
WHERE instance_id = sqlc.arg(instance_id) AND consumed_at IS NULL
AND ((CAST(sqlc.arg(scheduled) AS INTEGER) = 0 AND source_kind = 'trigger') OR
     (CAST(sqlc.arg(scheduled) AS INTEGER) = 1 AND source_kind = 'job' AND attempt_count < 3 AND json_array_length(sqlc.arg(event_ids)) = 1))
AND id IN (SELECT value FROM json_each(sqlc.arg(event_ids)));

-- name: ConsumeInstanceEventBatch :exec
UPDATE agent_instance_events SET consumed_at = sqlc.arg(now)
WHERE instance_id = sqlc.arg(instance_id) AND occurrence_id = sqlc.arg(occurrence_id) AND consumed_at IS NULL;

-- name: InsertAgentInstanceEvent :exec
INSERT INTO agent_instance_events (id, instance_id, trigger_id, run_id, summary, received_at,
 source_kind, job_id, expires_at, author_grant_ceiling, delivery_mode, respect_quiet_window, required_reads,
 action_id, action_linked_by, action_revision)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetInstanceEventReceipt :one
SELECT coalesce(CAST(json_extract(metadata_json, '$.instance_event_id') AS TEXT), '') AS event_id,
coalesce(CAST(json_extract(metadata_json, '$.instance_event_instance_id') AS TEXT), '') AS instance_id
FROM automation_runs WHERE id = ? AND profile_id = ? AND (trigger_id = ? OR job_id = ?);

-- name: RecordInstanceEventReceipt :exec
UPDATE automation_runs SET metadata_json = json_set(metadata_json,
'$.instance_event_id', sqlc.arg(event_id),
'$.instance_event_trigger_name', sqlc.arg(trigger_name), '$.instance_event_event', sqlc.arg(event),
'$.instance_event_instruction', sqlc.arg(instruction), '$.instance_event_instance_id', sqlc.arg(instance_id))
WHERE id = sqlc.arg(run_id);

-- name: CountOmittedInstanceEvents :one
SELECT count(*) FROM agent_instance_events
WHERE agent_instance_events.instance_id = sqlc.arg(instance_id) AND consumed_at IS NULL
AND source_kind = 'trigger' AND id NOT IN (SELECT retained.id FROM agent_instance_events AS retained WHERE retained.source_kind = 'trigger' AND retained.instance_id = sqlc.arg(instance_id) ORDER BY retained.received_at DESC, retained.id DESC LIMIT 200);

-- name: TrimInstanceEvents :exec
DELETE FROM agent_instance_events WHERE agent_instance_events.instance_id = sqlc.arg(instance_id)
AND source_kind = 'trigger' AND id NOT IN (SELECT retained.id FROM agent_instance_events AS retained WHERE retained.source_kind = 'trigger' AND retained.instance_id = sqlc.arg(instance_id) ORDER BY retained.received_at DESC, retained.id DESC LIMIT 200);

-- name: TrimConsumedScheduledEvents :exec
DELETE FROM agent_instance_events WHERE id IN (
 SELECT e.id FROM agent_instance_events e
 WHERE e.instance_id = ? AND e.source_kind = 'job' AND e.consumed_at IS NOT NULL
 ORDER BY e.consumed_at DESC, e.received_at DESC, e.id DESC LIMIT -1 OFFSET 200
);

-- name: AddOmittedInstanceEvents :exec
UPDATE agent_instance_wake_state SET events_omitted = events_omitted + sqlc.arg(omitted)
WHERE instance_id = sqlc.arg(instance_id);

-- name: PullForwardInstanceEventWake :exec
UPDATE agent_instance_wake_state SET next_wake_at = sqlc.arg(next_wake_at)
WHERE instance_id = sqlc.arg(instance_id) AND (next_wake_at = '' OR next_wake_at > sqlc.arg(next_wake_at));

-- name: LatestInstanceEventCheckReason :one
SELECT reason FROM agent_heartbeat_wake_events WHERE instance_id = ? AND result <> 'skipped'
ORDER BY created_at DESC, id DESC LIMIT 1;

-- name: CountPendingScheduledEvents :one
SELECT count(*) FROM agent_instance_events WHERE instance_id=? AND source_kind='job' AND consumed_at IS NULL;

-- name: GetScheduledOccurrenceEvent :one
SELECT * FROM agent_instance_events WHERE instance_id=? AND occurrence_id=? AND source_kind='job' AND consumed_at IS NULL LIMIT 1;

-- name: GetScheduledEventForAdmission :one
SELECT * FROM agent_instance_events WHERE instance_id=? AND id=? AND source_kind='job' AND consumed_at IS NULL;

-- name: ConsumeExpiredScheduledEvent :execrows
UPDATE agent_instance_events SET consumed_at=sqlc.arg(now)
WHERE agent_instance_events.id=sqlc.arg(id) AND agent_instance_events.instance_id=sqlc.arg(instance_id) AND consumed_at IS NULL AND source_kind='job'
AND NOT EXISTS (SELECT 1 FROM agent_instance_wake_state w WHERE w.instance_id=agent_instance_events.instance_id
 AND w.occurrence_id<>'' AND w.occurrence_id=agent_instance_events.occurrence_id);

-- name: UpsertJobReadStatus :exec
INSERT INTO agent_instance_job_read_status (job_id,instance_id,last_occurrence_id,last_run_id,last_checked_at,
 last_verified_at,last_read_status,last_error_code,unsatisfied_reads,updated_at)
SELECT sqlc.arg(job_id),sqlc.arg(instance_id),sqlc.arg(last_occurrence_id),sqlc.arg(last_run_id),sqlc.arg(last_checked_at),
 sqlc.arg(last_verified_at),sqlc.arg(last_read_status),sqlc.arg(last_error_code),sqlc.arg(unsatisfied_reads),sqlc.arg(updated_at)
FROM automation_jobs j JOIN agent_instances i ON i.id=sqlc.arg(instance_id)
WHERE j.id=sqlc.arg(job_id) AND j.profile_id=i.profile_id AND j.agent_name=i.agent_name AND coalesce(j.workspace_id,'')=i.workspace_id
ON CONFLICT(job_id) DO UPDATE SET instance_id=excluded.instance_id,last_occurrence_id=excluded.last_occurrence_id,
 last_run_id=excluded.last_run_id,last_checked_at=excluded.last_checked_at,
 last_verified_at=CASE WHEN excluded.last_verified_at='' AND agent_instance_job_read_status.instance_id=excluded.instance_id THEN agent_instance_job_read_status.last_verified_at ELSE excluded.last_verified_at END,
 last_read_status=excluded.last_read_status,last_error_code=excluded.last_error_code,unsatisfied_reads=excluded.unsatisfied_reads,updated_at=excluded.updated_at;

-- name: ListJobReadStatuses :many
SELECT st.* FROM agent_instance_job_read_status st
JOIN automation_jobs j ON j.id=st.job_id
JOIN agent_instances i ON i.id=st.instance_id AND i.profile_id=j.profile_id AND i.agent_name=j.agent_name AND i.workspace_id=coalesce(j.workspace_id,'')
WHERE st.job_id IN (SELECT value FROM json_each(sqlc.arg(job_ids))) AND i.archived_at IS NULL;
