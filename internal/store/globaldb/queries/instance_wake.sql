-- name: InsertInstanceWakeState :exec
INSERT INTO agent_instance_wake_state (instance_id) VALUES (?) ON CONFLICT DO NOTHING;

-- name: GetInstanceWakeState :one
SELECT * FROM agent_instance_wake_state WHERE instance_id = ?;

-- name: ListDueInstanceWakes :many
SELECT w.* FROM agent_instance_wake_state w JOIN agent_instances i ON i.id=w.instance_id
WHERE i.state='active' AND i.archived_at IS NULL AND i.checks_enabled=1
AND w.occurrence_id='' AND w.next_wake_at<=sqlc.arg(now)
AND NOT EXISTS (SELECT 1 FROM agent_instance_check_previews p WHERE p.instance_id=w.instance_id AND p.state='running')
AND NOT EXISTS (
    SELECT 1 FROM monthly_budget_state blocked
    WHERE blocked.profile_id=i.profile_id AND blocked.paused_at IS NOT NULL AND blocked.resumed_at IS NULL
      AND (blocked.scope=i.id OR (blocked.scope='global' AND NOT EXISTS (
         SELECT 1 FROM monthly_budget_state exception
         WHERE exception.profile_id=i.profile_id AND exception.scope=i.id
           AND exception.month=CAST(sqlc.arg(month) AS TEXT) AND exception.global_resumed_at>=blocked.paused_at
      )))
)
ORDER BY w.next_wake_at,w.instance_id LIMIT sqlc.arg(page_limit);

-- name: ListInflightInstanceWakes :many
SELECT * FROM agent_instance_wake_state WHERE occurrence_id<>'' ORDER BY instance_id;

-- name: AdmitInstanceWake :execrows
UPDATE agent_instance_wake_state
SET occurrence_id=sqlc.arg(occurrence_id), occurrence_started_at=sqlc.arg(now),
occurrence_day=sqlc.arg(occurrence_day), occurrence_zone=sqlc.arg(occurrence_zone),
triage_session_id='', occurrence_cancelled=0, sources_asked=sqlc.arg(sources_asked), source_outcomes_failed=sqlc.arg(source_outcomes_failed),
next_wake_at=CASE WHEN sqlc.arg(manual_check)=1 THEN next_wake_at ELSE sqlc.arg(next_wake_at) END
WHERE agent_instance_wake_state.instance_id=sqlc.arg(instance_id) AND occurrence_id=''
AND NOT EXISTS (SELECT 1 FROM agent_instance_check_previews p WHERE p.instance_id=agent_instance_wake_state.instance_id AND p.state='running')
AND (SELECT count(*) FROM agent_instance_wake_state AS inflight WHERE inflight.occurrence_id<>'')
 + (SELECT count(*) FROM agent_instance_check_previews WHERE state='running') < CAST(sqlc.arg(max_concurrent) AS INTEGER)
AND EXISTS (SELECT 1 FROM agent_instances i WHERE i.id=agent_instance_wake_state.instance_id AND i.state='active'
AND i.archived_at IS NULL AND i.checks_enabled=1)
AND (sqlc.arg(manual_check)=1 OR next_wake_at<=sqlc.arg(now) OR (sqlc.arg(expected_due)<>'' AND next_wake_at=sqlc.arg(expected_due)));

-- name: SkipInstanceWake :execrows
-- A waiting event stays unconsumed. It moves the next check to event_wake_at and never keeps the refused one due.
UPDATE agent_instance_wake_state SET next_wake_at=CASE
WHEN EXISTS (
  SELECT 1 FROM agent_instance_events e
  WHERE e.instance_id=agent_instance_wake_state.instance_id AND e.consumed_at IS NULL
) OR EXISTS (
  SELECT 1 FROM suspicious_content c
  WHERE c.instance_id=agent_instance_wake_state.instance_id AND c.state='released' AND c.cleared_at IS NULL
)
THEN CAST(sqlc.arg(event_wake_at) AS TEXT) ELSE CAST(sqlc.arg(next_wake_at) AS TEXT) END
WHERE agent_instance_wake_state.instance_id=sqlc.arg(instance_id) AND agent_instance_wake_state.occurrence_id='' AND next_wake_at=sqlc.arg(expected_due)
AND NOT EXISTS (SELECT 1 FROM agent_instance_check_previews p WHERE p.instance_id=agent_instance_wake_state.instance_id AND p.state='running')
AND (next_wake_at<=sqlc.arg(now) OR sqlc.arg(deferred)=1);

-- name: BindInstanceTriage :execrows
UPDATE agent_instance_wake_state SET triage_session_id=sqlc.arg(session_id)
WHERE instance_id=sqlc.arg(instance_id) AND occurrence_id=sqlc.arg(occurrence_id)
AND triage_session_id IN ('', sqlc.arg(session_id)) AND occurrence_cancelled=0;

-- name: CancelInstanceWake :exec
UPDATE agent_instance_wake_state SET occurrence_cancelled=1 WHERE instance_id=? AND occurrence_id<>'';

-- name: FinishInstanceWake :execrows
UPDATE agent_instance_wake_state SET occurrence_id='',triage_session_id='',occurrence_started_at='',
occurrence_day='', occurrence_zone='',occurrence_cancelled=0,
last_wake_at=sqlc.arg(now),
last_digest=CASE WHEN sqlc.arg(completed)=1 THEN sqlc.arg(digest) ELSE last_digest END,
last_digest_at=CASE WHEN sqlc.arg(completed)=1 THEN sqlc.arg(now) ELSE last_digest_at END,
automation_cursor=CASE WHEN sqlc.arg(completed)=1 THEN sqlc.arg(automation_cursor) ELSE automation_cursor END,
quiet_streak=sqlc.arg(quiet_streak),failure_streak=sqlc.arg(failure_streak),
next_wake_at=CASE WHEN sqlc.arg(next_wake_at)='' THEN next_wake_at
-- A release can arrive after admission. A successful check can also leave another release pending.
-- Keep the retry interval after a failed attempt unless a new release advanced the deadline.
WHEN sqlc.arg(hold_for_events)=1 AND (sqlc.arg(completed)=1 OR next_wake_at<=sqlc.arg(now))
AND EXISTS (
    SELECT 1 FROM suspicious_content c
    WHERE c.instance_id=agent_instance_wake_state.instance_id AND c.state='released' AND c.cleared_at IS NULL
)
THEN sqlc.arg(now)
WHEN sqlc.arg(hold_for_events)=1 AND next_wake_at<>'' AND next_wake_at<sqlc.arg(next_wake_at)
AND EXISTS (SELECT 1 FROM agent_instance_events e WHERE e.instance_id=agent_instance_wake_state.instance_id AND e.consumed_at IS NULL
 AND (CAST(sqlc.arg(observed_read_failure) AS INTEGER)=0 OR coalesce(e.occurrence_id,'')<>sqlc.arg(occurrence_id)))
THEN next_wake_at ELSE sqlc.arg(next_wake_at) END
WHERE agent_instance_wake_state.instance_id=sqlc.arg(instance_id) AND agent_instance_wake_state.occurrence_id=sqlc.arg(occurrence_id);

-- name: InsertInstanceWakeEvent :exec
-- A check can end after the removal of its workspace. History rows need the workspace, so none is written.
INSERT INTO agent_heartbeat_wake_events
(id,workspace_id,agent_name,source,result,reason,detail,denied_calls,occurrence_id,instance_id,created_at,expires_at,tools_status,read_status,unsatisfied_reads,read_evidence,sources_asked,source_outcomes_failed)
SELECT sqlc.arg(id),workspace_id,agent_name,sqlc.arg(source),sqlc.arg(result),sqlc.arg(reason),
sqlc.arg(detail),sqlc.arg(denied_calls),sqlc.arg(occurrence_id),sqlc.arg(instance_id),sqlc.arg(created_at),sqlc.arg(expires_at),sqlc.arg(tools_status),sqlc.arg(read_status),sqlc.arg(unsatisfied_reads),sqlc.arg(read_evidence),
coalesce(sqlc.narg(sources_asked), (SELECT sources_asked FROM agent_instance_wake_state WHERE instance_id=sqlc.arg(instance_id))) AS sources_asked,
CASE WHEN sqlc.arg(source_outcomes_failed)=1 OR (sqlc.arg(occurrence_id)<>'' AND EXISTS (
 SELECT 1 FROM agent_instance_wake_state WHERE instance_id=sqlc.arg(instance_id) AND source_outcomes_failed=1
)) THEN 1 ELSE 0 END AS source_outcomes_failed
FROM agent_instances WHERE agent_instances.id=sqlc.arg(instance_id)
AND (agent_instances.workspace_id='' OR EXISTS (SELECT 1 FROM workspaces w WHERE w.id=agent_instances.workspace_id));

-- name: SetInstanceChecks :execrows
UPDATE agent_instances SET checks_enabled=sqlc.arg(enabled), updated_at=sqlc.arg(now)
WHERE id=sqlc.arg(instance_id) AND archived_at IS NULL AND checks_enabled<>sqlc.arg(enabled);

-- name: ScheduleInstanceChecks :exec
UPDATE agent_instance_wake_state SET next_wake_at=sqlc.arg(next_wake_at)
WHERE instance_id=sqlc.arg(instance_id);

-- name: GetInstanceOccurrence :one
SELECT 'running' AS state, '' AS result, '' AS reason, '' AS report_id, '' AS read_status, '[]' AS unsatisfied_reads, '[]' AS read_evidence
FROM agent_instance_wake_state w WHERE w.instance_id=sqlc.arg(instance_id) AND w.occurrence_id=sqlc.arg(occurrence_id) AND w.occurrence_id<>''
UNION ALL
SELECT 'finished' AS state, e.result, e.reason, coalesce(r.id, '') AS report_id,e.read_status,e.unsatisfied_reads,e.read_evidence
FROM agent_heartbeat_wake_events e
LEFT JOIN agent_instance_reports r ON r.instance_id=e.instance_id AND r.source_key='occ:' || e.occurrence_id
WHERE e.instance_id=sqlc.arg(instance_id) AND e.occurrence_id=sqlc.arg(occurrence_id) AND e.occurrence_id<>''
LIMIT 1;

-- name: ListInstanceCheckIns :many
SELECT e.id, e.result, e.reason, e.detail, e.created_at, e.occurrence_id, e.tools_status, e.read_status, e.unsatisfied_reads, e.read_evidence FROM agent_heartbeat_wake_events e
WHERE e.instance_id=sqlc.arg(instance_id)
AND (sqlc.arg(cursor)='' OR (e.created_at, e.id) <
 (SELECT c.created_at, c.id FROM agent_heartbeat_wake_events c WHERE c.instance_id=sqlc.arg(instance_id) AND c.id=sqlc.arg(cursor)))
ORDER BY e.created_at DESC, e.id DESC LIMIT sqlc.arg(page_limit);

-- name: ResetInstanceWakeStreaks :exec
UPDATE agent_instance_wake_state SET quiet_streak=0, failure_streak=0 WHERE instance_id=?;

-- name: CountInstanceQuietCheckIns :one
SELECT count(*) FROM agent_heartbeat_wake_events
WHERE instance_id=sqlc.arg(instance_id) AND result='quiet'
AND created_at>sqlc.arg(after_time);

-- name: ResetMainInstanceQuietStreak :exec
UPDATE agent_instance_wake_state SET quiet_streak=0
WHERE instance_id IN (SELECT id FROM agent_instances WHERE main_session_id=? AND archived_at IS NULL);

-- name: MarkSessionInputUnattendedCounted :execrows
-- Claims the row's single unattended count; a retried turn finds it already set.
UPDATE session_input_queue SET unattended_counted = 1
WHERE id = sqlc.arg(id) AND unattended_counted = 0;

-- name: AdvanceInstanceUnattended :one
UPDATE agent_instance_wake_state SET unattended_turns=unattended_turns+1
WHERE instance_id=sqlc.arg(instance_id)
RETURNING unattended_turns;

-- name: ResetInstanceUnattended :exec
UPDATE agent_instance_wake_state SET unattended_turns=0, engaged_at=sqlc.arg(now)
WHERE instance_id=sqlc.arg(instance_id);

-- name: ListConfigRejectedWakeIDs :many
SELECT w.instance_id FROM agent_instance_wake_state w
JOIN agent_instances i ON i.id=w.instance_id
WHERE w.instance_id>sqlc.arg(after_id) AND w.occurrence_id=''
AND i.state='active' AND i.archived_at IS NULL AND i.checks_enabled=1
AND (SELECT e.reason FROM agent_heartbeat_wake_events e WHERE e.instance_id=w.instance_id
AND NOT (e.source='instance_check' AND e.result IN ('skipped','cancelled'))
ORDER BY e.created_at DESC,e.id DESC LIMIT 1)='triage_config_unavailable'
ORDER BY w.instance_id LIMIT sqlc.arg(page_limit);

-- name: RecoverConfigRejectedInstanceWake :execrows
UPDATE agent_instance_wake_state SET quiet_streak=0, failure_streak=0,
next_wake_at=CASE WHEN next_wake_at>sqlc.arg(next_wake_at) THEN sqlc.arg(next_wake_at) ELSE next_wake_at END
WHERE agent_instance_wake_state.instance_id=sqlc.arg(instance_id) AND occurrence_id=''
AND EXISTS (SELECT 1 FROM agent_instances i WHERE i.id=agent_instance_wake_state.instance_id AND i.state='active' AND i.archived_at IS NULL AND i.checks_enabled=1)
AND (SELECT reason FROM agent_heartbeat_wake_events e WHERE e.instance_id=agent_instance_wake_state.instance_id
AND NOT (e.source='instance_check' AND e.result IN ('skipped','cancelled'))
ORDER BY e.created_at DESC,e.id DESC LIMIT 1)='triage_config_unavailable';

-- name: GetInstanceWakeDiagnostic :one
SELECT reason FROM agent_heartbeat_wake_events
WHERE instance_id=? AND NOT (source='instance_check' AND result IN ('skipped','cancelled'))
ORDER BY created_at DESC,id DESC LIMIT 1;
