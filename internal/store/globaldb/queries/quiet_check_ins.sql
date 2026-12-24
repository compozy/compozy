-- name: ListFilteredInstanceCheckIns :many
WITH facts AS (
 SELECT e.*,
  CASE WHEN e.result IN ('quiet', 'reported') OR
   (e.result IN ('failed', 'cancelled') AND e.occurrence_id <> '' AND
    e.reason NOT IN ('triage_unsupported', 'triage_config_unavailable'))
   THEN 1 ELSE 0 END AS called_model,
  EXISTS (SELECT 1 FROM agent_heartbeat_source_outcomes o
   WHERE o.instance_id = e.instance_id AND o.check_id = CASE WHEN e.occurrence_id <> '' THEN e.occurrence_id ELSE e.id END
   AND o.result <> 'ok') AS source_failed,
  CASE WHEN e.sources_asked IS NULL OR e.source_outcomes_failed = 1 OR e.sources_asked > (SELECT count(*) FROM agent_heartbeat_source_outcomes o
   WHERE o.instance_id = e.instance_id AND o.check_id = CASE WHEN e.occurrence_id <> '' THEN e.occurrence_id ELSE e.id END)
   OR EXISTS (SELECT 1 FROM agent_heartbeat_source_outcomes o
   WHERE o.instance_id = e.instance_id AND o.check_id = CASE WHEN e.occurrence_id <> '' THEN e.occurrence_id ELSE e.id END AND o.items_missing > 0)
   THEN 'unknown' ELSE 'recorded' END AS evidence
 FROM agent_heartbeat_wake_events e WHERE e.instance_id <> ''
), classified AS (
 SELECT facts.*,
 CASE WHEN facts.called_model = 1 THEN ''
  WHEN facts.source_failed = 1 THEN 'source_failed'
  WHEN facts.reason IN ('quiet_window', 'outside_active_days') THEN 'outside_active_window'
  WHEN facts.reason = 'digest_unchanged' THEN 'nothing_changed'
  WHEN facts.reason = 'digest_empty' THEN 'nothing_found'
  ELSE 'not_run' END AS quiet_reason
 FROM facts
), agent_heartbeat_classified_checks AS (
SELECT classified.*, CASE WHEN classified.quiet_reason = 'not_run' THEN classified.reason ELSE '' END AS raw_reason
FROM classified
)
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

-- name: ListCheckInClassifications :many
WITH facts AS (
 SELECT e.*,
  CASE WHEN e.result IN ('quiet', 'reported') OR
   (e.result IN ('failed', 'cancelled') AND e.occurrence_id <> '' AND
    e.reason NOT IN ('triage_unsupported', 'triage_config_unavailable'))
   THEN 1 ELSE 0 END AS called_model,
  EXISTS (SELECT 1 FROM agent_heartbeat_source_outcomes o
   WHERE o.instance_id = e.instance_id AND o.check_id = CASE WHEN e.occurrence_id <> '' THEN e.occurrence_id ELSE e.id END
   AND o.result <> 'ok') AS source_failed,
  CASE WHEN e.sources_asked IS NULL OR e.source_outcomes_failed = 1 OR e.sources_asked > (SELECT count(*) FROM agent_heartbeat_source_outcomes o
   WHERE o.instance_id = e.instance_id AND o.check_id = CASE WHEN e.occurrence_id <> '' THEN e.occurrence_id ELSE e.id END)
   OR EXISTS (SELECT 1 FROM agent_heartbeat_source_outcomes o
   WHERE o.instance_id = e.instance_id AND o.check_id = CASE WHEN e.occurrence_id <> '' THEN e.occurrence_id ELSE e.id END AND o.items_missing > 0)
   THEN 'unknown' ELSE 'recorded' END AS evidence
 FROM agent_heartbeat_wake_events e WHERE e.instance_id <> ''
), classified AS (
 SELECT facts.*,
 CASE WHEN facts.called_model = 1 THEN ''
  WHEN facts.source_failed = 1 THEN 'source_failed'
  WHEN facts.reason IN ('quiet_window', 'outside_active_days') THEN 'outside_active_window'
  WHEN facts.reason = 'digest_unchanged' THEN 'nothing_changed'
  WHEN facts.reason = 'digest_empty' THEN 'nothing_found'
  ELSE 'not_run' END AS quiet_reason
 FROM facts
), agent_heartbeat_classified_checks AS (
SELECT classified.*, CASE WHEN classified.quiet_reason = 'not_run' THEN classified.reason ELSE '' END AS raw_reason
FROM classified
)
SELECT e.id, CAST(called_model AS INTEGER) AS called_model, CAST(quiet_reason AS TEXT) AS quiet_reason,
 CAST(evidence AS TEXT) AS evidence
FROM agent_heartbeat_classified_checks e
WHERE e.instance_id = sqlc.arg(instance_id) AND e.id IN (SELECT value FROM json_each(sqlc.arg(ids)));

-- name: ReadQuietHistoryFrom :one
SELECT CAST(coalesce(min(created_at), '') AS TEXT) AS history_from FROM agent_heartbeat_wake_events e WHERE e.sources_asked IS NOT NULL AND e.instance_id = ?;

-- name: ListQuietCheckInGroups :many
WITH facts AS (
 SELECT e.*,
  CASE WHEN e.result IN ('quiet', 'reported') OR
   (e.result IN ('failed', 'cancelled') AND e.occurrence_id <> '' AND
    e.reason NOT IN ('triage_unsupported', 'triage_config_unavailable'))
   THEN 1 ELSE 0 END AS called_model,
  EXISTS (SELECT 1 FROM agent_heartbeat_source_outcomes o
   WHERE o.instance_id = e.instance_id AND o.check_id = CASE WHEN e.occurrence_id <> '' THEN e.occurrence_id ELSE e.id END
   AND o.result <> 'ok') AS source_failed,
  CASE WHEN e.sources_asked IS NULL OR e.source_outcomes_failed = 1 OR e.sources_asked > (SELECT count(*) FROM agent_heartbeat_source_outcomes o
   WHERE o.instance_id = e.instance_id AND o.check_id = CASE WHEN e.occurrence_id <> '' THEN e.occurrence_id ELSE e.id END)
   OR EXISTS (SELECT 1 FROM agent_heartbeat_source_outcomes o
   WHERE o.instance_id = e.instance_id AND o.check_id = CASE WHEN e.occurrence_id <> '' THEN e.occurrence_id ELSE e.id END AND o.items_missing > 0)
   THEN 'unknown' ELSE 'recorded' END AS evidence
 FROM agent_heartbeat_wake_events e WHERE e.instance_id <> ''
), classified AS (
 SELECT facts.*,
 CASE WHEN facts.called_model = 1 THEN ''
  WHEN facts.source_failed = 1 THEN 'source_failed'
  WHEN facts.reason IN ('quiet_window', 'outside_active_days') THEN 'outside_active_window'
  WHEN facts.reason = 'digest_unchanged' THEN 'nothing_changed'
  WHEN facts.reason = 'digest_empty' THEN 'nothing_found'
  ELSE 'not_run' END AS quiet_reason
 FROM facts
), agent_heartbeat_classified_checks AS (
SELECT classified.*, CASE WHEN classified.quiet_reason = 'not_run' THEN classified.reason ELSE '' END AS raw_reason
FROM classified
)
SELECT CAST(called_model AS INTEGER) AS called_model, CAST(quiet_reason AS TEXT) AS reason, CAST(raw_reason AS TEXT) AS raw_reason, CAST(evidence AS TEXT) AS evidence,
 count(*) AS count, CAST(min(created_at) AS TEXT) AS first_at, CAST(max(created_at) AS TEXT) AS last_at
FROM agent_heartbeat_classified_checks e
WHERE e.sources_asked IS NOT NULL AND e.instance_id = sqlc.arg(instance_id)
AND (sqlc.arg(since) = '' OR created_at >= sqlc.arg(since))
AND (sqlc.arg(until) = '' OR created_at < sqlc.arg(until))
GROUP BY called_model, quiet_reason, raw_reason, evidence
ORDER BY quiet_reason, raw_reason, evidence;

-- name: ListQuietCheckInSources :many
WITH facts AS (
 SELECT e.*,
  CASE WHEN e.result IN ('quiet', 'reported') OR
   (e.result IN ('failed', 'cancelled') AND e.occurrence_id <> '' AND
    e.reason NOT IN ('triage_unsupported', 'triage_config_unavailable'))
   THEN 1 ELSE 0 END AS called_model,
  EXISTS (SELECT 1 FROM agent_heartbeat_source_outcomes o
   WHERE o.instance_id = e.instance_id AND o.check_id = CASE WHEN e.occurrence_id <> '' THEN e.occurrence_id ELSE e.id END
   AND o.result <> 'ok') AS source_failed,
  CASE WHEN e.sources_asked IS NULL OR e.source_outcomes_failed = 1 OR e.sources_asked > (SELECT count(*) FROM agent_heartbeat_source_outcomes o
   WHERE o.instance_id = e.instance_id AND o.check_id = CASE WHEN e.occurrence_id <> '' THEN e.occurrence_id ELSE e.id END)
   OR EXISTS (SELECT 1 FROM agent_heartbeat_source_outcomes o
   WHERE o.instance_id = e.instance_id AND o.check_id = CASE WHEN e.occurrence_id <> '' THEN e.occurrence_id ELSE e.id END AND o.items_missing > 0)
   THEN 'unknown' ELSE 'recorded' END AS evidence
 FROM agent_heartbeat_wake_events e WHERE e.instance_id <> ''
), classified AS (
 SELECT facts.*,
 CASE WHEN facts.called_model = 1 THEN ''
  WHEN facts.source_failed = 1 THEN 'source_failed'
  WHEN facts.reason IN ('quiet_window', 'outside_active_days') THEN 'outside_active_window'
  WHEN facts.reason = 'digest_unchanged' THEN 'nothing_changed'
  WHEN facts.reason = 'digest_empty' THEN 'nothing_found'
  ELSE 'not_run' END AS quiet_reason
 FROM facts
), agent_heartbeat_classified_checks AS (
SELECT classified.*, CASE WHEN classified.quiet_reason = 'not_run' THEN classified.reason ELSE '' END AS raw_reason
FROM classified
)
SELECT o.source_id, count(*) AS count, CAST(sum(e.called_model) AS INTEGER) AS called_model_count,
 CAST(sum(o.items) AS INTEGER) AS items,
 CAST(min(e.created_at) AS TEXT) AS first_at, CAST(max(e.created_at) AS TEXT) AS last_at,
 CAST(max(o.last_success_at) AS TEXT) AS last_success_at
FROM agent_heartbeat_classified_checks e JOIN agent_heartbeat_source_outcomes o
 ON o.instance_id = e.instance_id AND o.check_id = CASE WHEN e.occurrence_id <> '' THEN e.occurrence_id ELSE e.id END
WHERE e.sources_asked IS NOT NULL AND e.instance_id = sqlc.arg(instance_id)
AND (CAST(sqlc.arg(failed_only) AS INTEGER) = 0 OR o.result <> 'ok')
AND (CAST(sqlc.arg(reason) AS TEXT) = '' OR e.quiet_reason = CAST(sqlc.arg(reason) AS TEXT))
AND (CAST(sqlc.arg(reason) AS TEXT) = '' OR e.raw_reason = CAST(sqlc.arg(raw_reason) AS TEXT))
AND (CAST(sqlc.arg(evidence) AS TEXT) = '' OR e.evidence = CAST(sqlc.arg(evidence) AS TEXT))
AND (CAST(sqlc.arg(since) AS TEXT) = '' OR e.created_at >= CAST(sqlc.arg(since) AS TEXT))
AND (CAST(sqlc.arg(until) AS TEXT) = '' OR e.created_at < CAST(sqlc.arg(until) AS TEXT))
GROUP BY o.source_id ORDER BY o.source_id;

-- name: ReadLatestQuietSourceError :one
WITH facts AS (
 SELECT e.*,
  CASE WHEN e.result IN ('quiet', 'reported') OR
   (e.result IN ('failed', 'cancelled') AND e.occurrence_id <> '' AND
    e.reason NOT IN ('triage_unsupported', 'triage_config_unavailable'))
   THEN 1 ELSE 0 END AS called_model,
  EXISTS (SELECT 1 FROM agent_heartbeat_source_outcomes o
   WHERE o.instance_id = e.instance_id AND o.check_id = CASE WHEN e.occurrence_id <> '' THEN e.occurrence_id ELSE e.id END
   AND o.result <> 'ok') AS source_failed,
  CASE WHEN e.sources_asked IS NULL OR e.source_outcomes_failed = 1 OR e.sources_asked > (SELECT count(*) FROM agent_heartbeat_source_outcomes o
   WHERE o.instance_id = e.instance_id AND o.check_id = CASE WHEN e.occurrence_id <> '' THEN e.occurrence_id ELSE e.id END)
   OR EXISTS (SELECT 1 FROM agent_heartbeat_source_outcomes o
   WHERE o.instance_id = e.instance_id AND o.check_id = CASE WHEN e.occurrence_id <> '' THEN e.occurrence_id ELSE e.id END AND o.items_missing > 0)
   THEN 'unknown' ELSE 'recorded' END AS evidence
 FROM agent_heartbeat_wake_events e WHERE e.instance_id <> ''
), classified AS (
 SELECT facts.*,
 CASE WHEN facts.called_model = 1 THEN ''
  WHEN facts.source_failed = 1 THEN 'source_failed'
  WHEN facts.reason IN ('quiet_window', 'outside_active_days') THEN 'outside_active_window'
  WHEN facts.reason = 'digest_unchanged' THEN 'nothing_changed'
  WHEN facts.reason = 'digest_empty' THEN 'nothing_found'
  ELSE 'not_run' END AS quiet_reason
 FROM facts
), agent_heartbeat_classified_checks AS (
SELECT classified.*, CASE WHEN classified.quiet_reason = 'not_run' THEN classified.reason ELSE '' END AS raw_reason
FROM classified
)
SELECT o.error_code, o.error_detail FROM agent_heartbeat_classified_checks e JOIN agent_heartbeat_source_outcomes o
 ON o.instance_id = e.instance_id AND o.check_id = CASE WHEN e.occurrence_id <> '' THEN e.occurrence_id ELSE e.id END
WHERE e.sources_asked IS NOT NULL AND e.instance_id = sqlc.arg(instance_id) AND o.source_id = sqlc.arg(source_id) AND o.result <> 'ok'
AND (sqlc.arg(reason) = '' OR e.quiet_reason = sqlc.arg(reason))
AND (sqlc.arg(raw_reason) = '' OR e.raw_reason = sqlc.arg(raw_reason))
AND (sqlc.arg(evidence) = '' OR e.evidence = sqlc.arg(evidence))
AND (sqlc.arg(since) = '' OR e.created_at >= sqlc.arg(since))
AND (sqlc.arg(until) = '' OR e.created_at < sqlc.arg(until))
ORDER BY e.created_at DESC, e.id DESC LIMIT 1;
