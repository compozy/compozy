-- +goose Up
ALTER TABLE agent_heartbeat_wake_events ADD COLUMN sources_asked INTEGER CHECK (sources_asked >= 0);
ALTER TABLE agent_heartbeat_wake_events ADD COLUMN source_outcomes_failed INTEGER NOT NULL DEFAULT 0 CHECK (source_outcomes_failed IN (0, 1));
ALTER TABLE agent_instance_wake_state ADD COLUMN sources_asked INTEGER CHECK (sources_asked >= 0);
ALTER TABLE agent_instance_wake_state ADD COLUMN source_outcomes_failed INTEGER NOT NULL DEFAULT 0 CHECK (source_outcomes_failed IN (0, 1));
-- create "agent_heartbeat_source_outcomes" table
CREATE TABLE `agent_heartbeat_source_outcomes` (`check_id` text NOT NULL, `instance_id` text NOT NULL, `source_id` text NOT NULL, `polled` integer NOT NULL, `result` text NOT NULL, `items` integer NOT NULL DEFAULT 0, `items_missing` integer NOT NULL DEFAULT 0, `error_code` text NOT NULL DEFAULT '', `error_detail` text NOT NULL DEFAULT '', `last_success_at` text NOT NULL DEFAULT '', `created_at` text NOT NULL, `expires_at` text NOT NULL, PRIMARY KEY (`check_id`, `source_id`), CONSTRAINT `0` FOREIGN KEY (`instance_id`) REFERENCES `agent_instances` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (polled IN (0, 1)), CHECK (items >= 0), CHECK (items_missing >= 0));
-- create index "idx_heartbeat_source_outcomes_instance_created" to table: "agent_heartbeat_source_outcomes"
CREATE INDEX `idx_heartbeat_source_outcomes_instance_created` ON `agent_heartbeat_source_outcomes` (`instance_id`, `created_at`);
-- create index "idx_heartbeat_source_outcomes_expires" to table: "agent_heartbeat_source_outcomes"
CREATE INDEX `idx_heartbeat_source_outcomes_expires` ON `agent_heartbeat_source_outcomes` (`expires_at`);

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
