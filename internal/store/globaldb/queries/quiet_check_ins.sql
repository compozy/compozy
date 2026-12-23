-- name: ListFilteredInstanceCheckIns :many
SELECT e.id, e.result, e.reason, e.detail, e.created_at, e.occurrence_id, e.tools_status,
 e.read_status, e.unsatisfied_reads, e.read_evidence
FROM agent_heartbeat_classified_checks e
WHERE e.sources_asked IS NOT NULL AND e.instance_id = sqlc.arg(instance_id)
AND (sqlc.arg(quiet_reason) = '' OR e.quiet_reason = sqlc.arg(quiet_reason))
AND (sqlc.arg(raw_reason) = '' OR e.raw_reason = sqlc.arg(raw_reason))
AND (sqlc.arg(evidence) = '' OR e.evidence = sqlc.arg(evidence))
AND (sqlc.arg(since) = '' OR e.created_at >= sqlc.arg(since))
AND (sqlc.arg(until) = '' OR e.created_at < sqlc.arg(until))
AND (sqlc.arg(failed_source) = '' OR EXISTS (SELECT 1 FROM agent_heartbeat_source_outcomes o
 WHERE o.instance_id = e.instance_id AND o.check_id = CASE WHEN e.occurrence_id <> '' THEN e.occurrence_id ELSE e.id END
 AND o.source_id = sqlc.arg(failed_source) AND o.result <> 'ok'))
AND (sqlc.arg(cursor) = '' OR (e.created_at, e.id) <
 (SELECT c.created_at, c.id FROM agent_heartbeat_wake_events c WHERE c.instance_id=sqlc.arg(instance_id) AND c.id=sqlc.arg(cursor)))
ORDER BY e.created_at DESC, e.id DESC LIMIT sqlc.arg(page_limit);

-- name: ReadCheckInClassification :one
SELECT CAST(called_model AS INTEGER) AS called_model, CAST(quiet_reason AS TEXT) AS quiet_reason,
 CAST(evidence AS TEXT) AS evidence
FROM agent_heartbeat_classified_checks e WHERE e.instance_id = ? AND e.id = ?;

-- name: ReadQuietCheckInTotals :one
SELECT count(*) AS recorded_total,
 CAST(coalesce(sum(called_model), 0) AS INTEGER) AS called_model_total,
 CAST(coalesce(sum(evidence = 'unknown'), 0) AS INTEGER) AS unknown_total
FROM agent_heartbeat_classified_checks e
WHERE e.sources_asked IS NOT NULL AND e.instance_id = sqlc.arg(instance_id)
AND (sqlc.arg(since) = '' OR created_at >= sqlc.arg(since))
AND (sqlc.arg(until) = '' OR created_at < sqlc.arg(until));

-- name: ReadQuietHistoryFrom :one
SELECT CAST(coalesce(min(created_at), '') AS TEXT) AS history_from FROM agent_heartbeat_wake_events e WHERE e.sources_asked IS NOT NULL AND e.instance_id = ?;

-- name: ListQuietCheckInGroups :many
SELECT CAST(quiet_reason AS TEXT) AS reason, CAST(raw_reason AS TEXT) AS raw_reason, CAST(evidence AS TEXT) AS evidence,
 count(*) AS count, CAST(min(created_at) AS TEXT) AS first_at, CAST(max(created_at) AS TEXT) AS last_at
FROM agent_heartbeat_classified_checks e
WHERE e.sources_asked IS NOT NULL AND e.instance_id = sqlc.arg(instance_id) AND called_model = 0
AND (sqlc.arg(since) = '' OR created_at >= sqlc.arg(since))
AND (sqlc.arg(until) = '' OR created_at < sqlc.arg(until))
AND (sqlc.arg(reason) = '' OR quiet_reason = sqlc.arg(reason))
GROUP BY quiet_reason, raw_reason, evidence
ORDER BY quiet_reason, raw_reason, evidence;

-- name: ListQuietSourceFailures :many
SELECT o.source_id, count(*) AS count, CAST(sum(e.called_model) AS INTEGER) AS called_model_count,
 CAST(min(e.created_at) AS TEXT) AS first_at, CAST(max(e.created_at) AS TEXT) AS last_at,
 CAST(max(o.last_success_at) AS TEXT) AS last_success_at
FROM agent_heartbeat_classified_checks e JOIN agent_heartbeat_source_outcomes o
 ON o.instance_id = e.instance_id AND o.check_id = CASE WHEN e.occurrence_id <> '' THEN e.occurrence_id ELSE e.id END
WHERE e.sources_asked IS NOT NULL AND e.instance_id = sqlc.arg(instance_id) AND o.result <> 'ok'
AND (sqlc.arg(since) = '' OR e.created_at >= sqlc.arg(since))
AND (sqlc.arg(until) = '' OR e.created_at < sqlc.arg(until))
GROUP BY o.source_id ORDER BY o.source_id;

-- name: ListQuietGroupSources :many
SELECT o.source_id, CAST(sum(o.items) AS INTEGER) AS items,
 CAST(max(o.last_success_at) AS TEXT) AS last_success_at
FROM agent_heartbeat_classified_checks e JOIN agent_heartbeat_source_outcomes o
 ON o.instance_id = e.instance_id AND o.check_id = CASE WHEN e.occurrence_id <> '' THEN e.occurrence_id ELSE e.id END
WHERE e.sources_asked IS NOT NULL AND e.instance_id = sqlc.arg(instance_id)
AND CAST(e.quiet_reason AS TEXT) = CAST(sqlc.arg(reason) AS TEXT)
AND CAST(e.raw_reason AS TEXT) = CAST(sqlc.arg(raw_reason) AS TEXT)
AND CAST(e.evidence AS TEXT) = CAST(sqlc.arg(evidence) AS TEXT)
AND (sqlc.arg(since) = '' OR e.created_at >= sqlc.arg(since))
AND (sqlc.arg(until) = '' OR e.created_at < sqlc.arg(until))
GROUP BY o.source_id ORDER BY o.source_id;

-- name: ReadLatestQuietSourceError :one
SELECT o.error_code, o.error_detail FROM agent_heartbeat_classified_checks e JOIN agent_heartbeat_source_outcomes o
 ON o.instance_id = e.instance_id AND o.check_id = CASE WHEN e.occurrence_id <> '' THEN e.occurrence_id ELSE e.id END
WHERE e.sources_asked IS NOT NULL AND e.instance_id = sqlc.arg(instance_id) AND o.source_id = sqlc.arg(source_id) AND o.result <> 'ok'
AND (sqlc.arg(reason) = '' OR e.quiet_reason = sqlc.arg(reason))
AND (sqlc.arg(raw_reason) = '' OR e.raw_reason = sqlc.arg(raw_reason))
AND (sqlc.arg(evidence) = '' OR e.evidence = sqlc.arg(evidence))
AND (sqlc.arg(since) = '' OR e.created_at >= sqlc.arg(since))
AND (sqlc.arg(until) = '' OR e.created_at < sqlc.arg(until))
ORDER BY e.created_at DESC, e.id DESC LIMIT 1;
