CREATE VIEW agent_heartbeat_classified_checks AS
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
)
SELECT classified.*, CASE WHEN classified.quiet_reason = 'not_run' THEN classified.reason ELSE '' END AS raw_reason
FROM classified;
