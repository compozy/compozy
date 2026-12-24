-- name: ClearAdmittedSourceOutcomeFailure :exec
UPDATE agent_instance_wake_state SET source_outcomes_failed=0 WHERE instance_id=? AND occurrence_id=?;

-- name: ClearSkippedSourceOutcomeFailure :exec
UPDATE agent_heartbeat_wake_events SET source_outcomes_failed=0 WHERE instance_id=? AND id=?;

-- name: InsertHeartbeatSourceOutcome :exec
INSERT INTO agent_heartbeat_source_outcomes
(check_id, instance_id, source_id, polled, result, items, error_code, error_detail, last_success_at, created_at, expires_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: RaiseHeartbeatSourceItemsMissing :execrows
UPDATE agent_heartbeat_source_outcomes SET items_missing = items_missing + sqlc.arg(missing)
WHERE instance_id = sqlc.arg(instance_id) AND check_id = sqlc.arg(check_id) AND source_id = sqlc.arg(source_id);

-- name: FinishHeartbeatSourceOutcomes :exec
UPDATE agent_heartbeat_source_outcomes SET expires_at = sqlc.arg(expires_at)
WHERE instance_id = sqlc.arg(instance_id) AND check_id = sqlc.arg(check_id);

-- name: ListHeartbeatSourceOutcomes :many
SELECT * FROM agent_heartbeat_source_outcomes
WHERE instance_id = sqlc.arg(instance_id) AND check_id = sqlc.arg(check_id)
ORDER BY source_id;

-- name: ListHeartbeatSourceOutcomesOfChecks :many
SELECT * FROM agent_heartbeat_source_outcomes
WHERE instance_id = sqlc.arg(instance_id) AND check_id IN (SELECT value FROM json_each(sqlc.arg(check_ids)))
ORDER BY check_id, source_id;

-- name: SweepHeartbeatSourceOutcomes :exec
DELETE FROM agent_heartbeat_source_outcomes
WHERE agent_heartbeat_source_outcomes.expires_at < sqlc.arg(cutoff)
AND NOT EXISTS (SELECT 1 FROM agent_instance_wake_state w WHERE w.instance_id = agent_heartbeat_source_outcomes.instance_id AND w.occurrence_id = agent_heartbeat_source_outcomes.check_id)
AND NOT EXISTS (SELECT 1 FROM agent_heartbeat_wake_events e WHERE e.instance_id = agent_heartbeat_source_outcomes.instance_id AND (e.id = agent_heartbeat_source_outcomes.check_id OR e.occurrence_id = agent_heartbeat_source_outcomes.check_id));
