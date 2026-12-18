-- +goose Up
-- disable the enforcement of foreign-keys constraints
PRAGMA foreign_keys = off;
-- create "new_automation_jobs" table
CREATE TABLE `new_automation_jobs` (`id` text NULL, `profile_id` text NOT NULL, `scope` text NOT NULL, `name` text NOT NULL, `agent_name` text NOT NULL, `workspace_id` text NULL, `prompt` text NOT NULL, `schedule` text NULL, `task` text NULL, `enabled` boolean NOT NULL DEFAULT 1, `retry` text NOT NULL, `fire_limit` text NOT NULL, `source` text NOT NULL DEFAULT 'dynamic', `target_kind` text NOT NULL DEFAULT 'agent', `loop_workspace_id` text NULL, `loop_name` text NULL, `loop_inputs` text NULL, `loop_input_mapping` text NULL, `loop_input_command` text NULL, `created_at` text NOT NULL, `updated_at` text NOT NULL, `grant_ceiling` text NOT NULL DEFAULT '', `target_instance_scope` text NOT NULL DEFAULT '', `expires_at` text NULL, `delivery_mode` text NOT NULL DEFAULT 'check', `respect_quiet_window` integer NOT NULL DEFAULT 1, `required_reads` text NOT NULL DEFAULT '[]', PRIMARY KEY (`id`), CONSTRAINT `0` FOREIGN KEY (`loop_workspace_id`) REFERENCES `workspaces` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT `1` FOREIGN KEY (`workspace_id`) REFERENCES `workspaces` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT `2` FOREIGN KEY (`profile_id`) REFERENCES `profiles` (`id`) ON UPDATE NO ACTION ON DELETE NO ACTION, CHECK (scope IN ('global', 'workspace')), CHECK (target_kind IN ('agent', 'loop', 'agent_instance')), CHECK (delivery_mode IN ('check', 'report_always')), CHECK (respect_quiet_window IN (0, 1)), CHECK (json_valid(required_reads) AND json_type(required_reads) = 'array'), CHECK (
			(scope = 'global' AND workspace_id IS NULL) OR
			(scope = 'workspace' AND workspace_id IS NOT NULL)
		));
-- copy rows from old table "automation_jobs" to new temporary table "new_automation_jobs"
INSERT INTO `new_automation_jobs` (`id`, `profile_id`, `scope`, `name`, `agent_name`, `workspace_id`, `prompt`, `schedule`, `task`, `enabled`, `retry`, `fire_limit`, `source`, `target_kind`, `loop_workspace_id`, `loop_name`, `loop_inputs`, `loop_input_mapping`, `loop_input_command`, `created_at`, `updated_at`, `grant_ceiling`) SELECT `id`, `profile_id`, `scope`, `name`, `agent_name`, `workspace_id`, `prompt`, `schedule`, `task`, `enabled`, `retry`, `fire_limit`, `source`, `target_kind`, `loop_workspace_id`, `loop_name`, `loop_inputs`, `loop_input_mapping`, `loop_input_command`, `created_at`, `updated_at`, `grant_ceiling` FROM `automation_jobs`;
-- drop trigger "agent_heartbeat_wake_events_workspace_insert_guard" before applying its declarative change
DROP TRIGGER IF EXISTS `agent_heartbeat_wake_events_workspace_insert_guard`;
-- drop trigger "agent_heartbeat_wake_events_workspace_update_guard" before applying its declarative change
DROP TRIGGER IF EXISTS `agent_heartbeat_wake_events_workspace_update_guard`;
-- drop trigger "automation_jobs_profile_owner_active" before applying its declarative change
DROP TRIGGER IF EXISTS `automation_jobs_profile_owner_active`;
-- drop trigger "automation_jobs_profile_owner_immutable" before applying its declarative change
DROP TRIGGER IF EXISTS `automation_jobs_profile_owner_immutable`;
-- drop trigger "automation_watch_events_after_insert" before applying its declarative change
DROP TRIGGER IF EXISTS `automation_watch_events_after_insert`;
-- drop trigger "automation_watch_events_after_terminal_update" before applying its declarative change
DROP TRIGGER IF EXISTS `automation_watch_events_after_terminal_update`;
-- drop trigger "workspace_scope_cleanup_after_delete" before applying its declarative change
DROP TRIGGER IF EXISTS `workspace_scope_cleanup_after_delete`;
-- drop "automation_jobs" table after copying rows
DROP TABLE `automation_jobs`;
-- rename temporary table "new_automation_jobs" to "automation_jobs"
ALTER TABLE `new_automation_jobs` RENAME TO `automation_jobs`;
-- create index "idx_automation_jobs_enabled" to table: "automation_jobs"
CREATE INDEX `idx_automation_jobs_enabled` ON `automation_jobs` (`enabled`);
-- create index "idx_automation_jobs_profile" to table: "automation_jobs"
CREATE INDEX `idx_automation_jobs_profile` ON `automation_jobs` (`profile_id`, `id`);
-- create index "idx_automation_jobs_instance_target" to table: "automation_jobs"
CREATE INDEX `idx_automation_jobs_instance_target` ON `automation_jobs` (`profile_id`, `agent_name`, `workspace_id`) WHERE target_kind = 'agent_instance';
-- create index "idx_automation_jobs_loop_target" to table: "automation_jobs"
CREATE INDEX `idx_automation_jobs_loop_target` ON `automation_jobs` (`loop_name`, `loop_workspace_id`) WHERE target_kind = 'loop';
-- create index "uq_automation_jobs_global_name" to table: "automation_jobs"
CREATE UNIQUE INDEX `uq_automation_jobs_global_name` ON `automation_jobs` (`name`) WHERE scope = 'global';
-- create index "uq_automation_jobs_workspace_name" to table: "automation_jobs"
CREATE UNIQUE INDEX `uq_automation_jobs_workspace_name` ON `automation_jobs` (`workspace_id`, `name`) WHERE scope = 'workspace';
-- create "new_agent_instance_events" table
CREATE TABLE `new_agent_instance_events` (`id` text NULL, `instance_id` text NOT NULL, `trigger_id` text NOT NULL, `run_id` text NOT NULL, `summary` text NOT NULL, `received_at` text NOT NULL, `consumed_at` text NULL, `occurrence_id` text NULL, `source_kind` text NOT NULL DEFAULT 'trigger', `job_id` text NOT NULL DEFAULT '', `expires_at` text NULL, `author_grant_ceiling` text NOT NULL DEFAULT '', `delivery_mode` text NOT NULL DEFAULT 'check', `respect_quiet_window` integer NOT NULL DEFAULT 1, `required_reads` text NOT NULL DEFAULT '[]', `attempt_count` integer NOT NULL DEFAULT 0, PRIMARY KEY (`id`), CONSTRAINT `0` FOREIGN KEY (`instance_id`) REFERENCES `agent_instances` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (source_kind IN ('trigger', 'job')), CHECK (author_grant_ceiling IN ('', 'unrestricted')), CHECK (delivery_mode IN ('check', 'report_always')), CHECK (respect_quiet_window IN (0, 1)), CHECK (json_valid(required_reads) AND json_type(required_reads) = 'array'), CHECK (attempt_count >= 0));
-- copy rows from old table "agent_instance_events" to new temporary table "new_agent_instance_events"
INSERT INTO `new_agent_instance_events` (`id`, `instance_id`, `trigger_id`, `run_id`, `summary`, `received_at`, `consumed_at`, `occurrence_id`) SELECT `id`, `instance_id`, `trigger_id`, `run_id`, `summary`, `received_at`, `consumed_at`, `occurrence_id` FROM `agent_instance_events`;
-- drop "agent_instance_events" table after copying rows
DROP TABLE `agent_instance_events`;
-- rename temporary table "new_agent_instance_events" to "agent_instance_events"
ALTER TABLE `new_agent_instance_events` RENAME TO `agent_instance_events`;
-- create index "agent_instance_events_run_id" to table: "agent_instance_events"
CREATE UNIQUE INDEX `agent_instance_events_run_id` ON `agent_instance_events` (`run_id`);
-- create index "idx_agent_instance_events_quiet_override" to table: "agent_instance_events"
CREATE INDEX `idx_agent_instance_events_quiet_override` ON `agent_instance_events` (`instance_id`, `consumed_at`, `respect_quiet_window`, `received_at`, `id`);
-- create index "idx_agent_instance_events_source_unread" to table: "agent_instance_events"
CREATE INDEX `idx_agent_instance_events_source_unread` ON `agent_instance_events` (`instance_id`, `source_kind`, `consumed_at`, `received_at`, `id`);
-- create index "idx_agent_instance_events_unread" to table: "agent_instance_events"
CREATE INDEX `idx_agent_instance_events_unread` ON `agent_instance_events` (`instance_id`, `consumed_at`, `received_at`, `id`);
-- create "new_agent_heartbeat_wake_events" table
CREATE TABLE `new_agent_heartbeat_wake_events` (`id` text NULL, `workspace_id` text NOT NULL, `agent_name` text NOT NULL, `session_id` text NULL, `policy_snapshot_id` text NULL, `source` text NOT NULL, `result` text NOT NULL, `reason` text NOT NULL, `detail` text NOT NULL DEFAULT '', `denied_calls` integer NOT NULL DEFAULT 0, `occurrence_id` text NOT NULL DEFAULT '', `tools_status` text NOT NULL DEFAULT 'unavailable', `instance_id` text NOT NULL DEFAULT '', `synthetic_prompt_id` text NULL, `created_at` text NOT NULL, `expires_at` text NOT NULL, `read_status` text NOT NULL DEFAULT '', `unsatisfied_reads` text NOT NULL DEFAULT '[]', `read_evidence` text NOT NULL DEFAULT '[]', PRIMARY KEY (`id`), CONSTRAINT `0` FOREIGN KEY (`policy_snapshot_id`) REFERENCES `agent_heartbeat_snapshots` (`id`) ON UPDATE NO ACTION ON DELETE SET NULL, CONSTRAINT `1` FOREIGN KEY (`session_id`) REFERENCES `sessions` (`id`) ON UPDATE NO ACTION ON DELETE SET NULL, CHECK (source IN ('scheduler', 'manual', 'harness_reentry', 'timer', 'instance_check')), CHECK (
				result IN ('sent', 'skipped', 'coalesced', 'rate_limited', 'failed', 'quiet', 'cancelled', 'reported')
			), CHECK (
				reason IN (
					'wake_sent',
					'heartbeat_disabled',
					'heartbeat_invalid',
					'heartbeat_no_policy',
					'heartbeat_rate_limited',
					'heartbeat_no_eligible_session',
					'cooldown_active',
					'quiet_window',
					'session_not_found',
					'session_unhealthy',
					'session_not_attachable',
					'session_prompt_active',
					'session_prompt_active_race',
					'synthetic_prompt_failed',
					'wake_coalesced',
					'quiet',
					'reported',
					'cancelled',
					'source_poll_in_flight', 'digest_empty',
					'digest_unchanged',
					'policy_disabled',
					'definition_not_always_on',
					'definition_missing',
					'no_slot',
					'hook_cancelled',
					'duplicate_suppressed',
					'triage_unsupported',
					'triage_output_invalid',
					'triage_timeout',
					'triage_interrupted',
					'triage_config_unavailable',
					'triage_failed',
					'incomplete_read',
					'scheduled_briefing',
					'outside_active_days'
				)
			), CHECK (denied_calls >= 0), CHECK (read_status IN ('', 'ok', 'incomplete_read', 'skipped', 'failed')), CHECK (json_valid(unsatisfied_reads)), CHECK (json_valid(read_evidence)));
-- copy rows from old table "agent_heartbeat_wake_events" to new temporary table "new_agent_heartbeat_wake_events"
INSERT INTO `new_agent_heartbeat_wake_events` (`id`, `workspace_id`, `agent_name`, `session_id`, `policy_snapshot_id`, `source`, `result`, `reason`, `detail`, `denied_calls`, `occurrence_id`, `tools_status`, `instance_id`, `synthetic_prompt_id`, `created_at`, `expires_at`) SELECT `id`, `workspace_id`, `agent_name`, `session_id`, `policy_snapshot_id`, `source`, `result`, `reason`, `detail`, `denied_calls`, `occurrence_id`, `tools_status`, `instance_id`, `synthetic_prompt_id`, `created_at`, `expires_at` FROM `agent_heartbeat_wake_events`;
-- drop "agent_heartbeat_wake_events" table after copying rows
DROP TABLE `agent_heartbeat_wake_events`;
-- rename temporary table "new_agent_heartbeat_wake_events" to "agent_heartbeat_wake_events"
ALTER TABLE `new_agent_heartbeat_wake_events` RENAME TO `agent_heartbeat_wake_events`;
-- create index "idx_agent_heartbeat_wake_events_agent_created" to table: "agent_heartbeat_wake_events"
CREATE INDEX `idx_agent_heartbeat_wake_events_agent_created` ON `agent_heartbeat_wake_events` (`workspace_id`, `agent_name`, `created_at` DESC, `id` DESC);
-- create index "idx_agent_heartbeat_wake_events_expires" to table: "agent_heartbeat_wake_events"
CREATE INDEX `idx_agent_heartbeat_wake_events_expires` ON `agent_heartbeat_wake_events` (`expires_at`);
-- create index "idx_agent_heartbeat_wake_events_session" to table: "agent_heartbeat_wake_events"
CREATE INDEX `idx_agent_heartbeat_wake_events_session` ON `agent_heartbeat_wake_events` (`session_id`);
-- create index "idx_agent_wake_events_activity" to table: "agent_heartbeat_wake_events"
CREATE INDEX `idx_agent_wake_events_activity` ON `agent_heartbeat_wake_events` (`instance_id`, `result`, `created_at`);
-- create "new_agent_instance_reports" table
CREATE TABLE `new_agent_instance_reports` (`id` text NULL, `instance_id` text NOT NULL, `source_key` text NOT NULL, `kind` text NOT NULL, `payload` text NOT NULL, `fingerprint` text NOT NULL DEFAULT '', `state` text NOT NULL DEFAULT 'pending', `prompt_admission_id` text NOT NULL DEFAULT '', `event_session_id` text NOT NULL DEFAULT '', `event_seq` integer NOT NULL DEFAULT 0, `created_at` text NOT NULL, `delivered_at` text NULL, `recovery_noted` integer NOT NULL DEFAULT 0, `picks_tracked` integer NOT NULL DEFAULT 0, PRIMARY KEY (`id`), CONSTRAINT `0` FOREIGN KEY (`instance_id`) REFERENCES `agent_instances` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (kind IN ('proposal', 'failure', 'approval_expired', 'interrupted', 'rotation_failed', 'rotation_deferred', 'activity')), CHECK (json_valid(payload)), CHECK (state IN ('pending', 'reserved', 'delivered', 'indeterminate')), CHECK (recovery_noted IN (0, 1)), CHECK (picks_tracked IN (0, 1)));
-- copy rows from old table "agent_instance_reports" to new temporary table "new_agent_instance_reports"
INSERT INTO `new_agent_instance_reports` (`id`, `instance_id`, `source_key`, `kind`, `payload`, `fingerprint`, `state`, `prompt_admission_id`, `event_session_id`, `event_seq`, `created_at`, `delivered_at`, `recovery_noted`) SELECT `id`, `instance_id`, `source_key`, `kind`, `payload`, `fingerprint`, `state`, `prompt_admission_id`, `event_session_id`, `event_seq`, `created_at`, `delivered_at`, `recovery_noted` FROM `agent_instance_reports`;
-- drop "agent_instance_reports" table after copying rows
DROP TABLE `agent_instance_reports`;
-- rename temporary table "new_agent_instance_reports" to "agent_instance_reports"
ALTER TABLE `new_agent_instance_reports` RENAME TO `agent_instance_reports`;
-- Only action proposals with an explicit tracking marker have durable picks.
UPDATE agent_instance_reports SET picks_tracked = 1
WHERE kind = 'proposal' AND source_key NOT LIKE 'skill_review:%'
  AND json_extract(payload, '$.picks_tracked') = 1;
-- create index "agent_instance_reports_source_key" to table: "agent_instance_reports"
CREATE UNIQUE INDEX `agent_instance_reports_source_key` ON `agent_instance_reports` (`source_key`);
-- create index "idx_agent_instance_reports_history" to table: "agent_instance_reports"
CREATE INDEX `idx_agent_instance_reports_history` ON `agent_instance_reports` (`instance_id`, `created_at`, `id`);
-- create index "idx_agent_instance_reports_pending" to table: "agent_instance_reports"
CREATE INDEX `idx_agent_instance_reports_pending` ON `agent_instance_reports` (`instance_id`, `state`, `created_at`, `id`);
-- create index "idx_agent_instance_reports_unnoted" to table: "agent_instance_reports"
CREATE INDEX `idx_agent_instance_reports_unnoted` ON `agent_instance_reports` (`id`) WHERE state = 'indeterminate' AND recovery_noted = 0;
-- create "new_agent_instance_check_tool_calls" table
CREATE TABLE `new_agent_instance_check_tool_calls` (`instance_id` text NOT NULL, `occurrence_id` text NOT NULL, `seq` integer NOT NULL, `tool_id` text NOT NULL, `backend` text NOT NULL, `mcp_server` text NULL, `access` text NOT NULL, `decision` text NOT NULL, `deny_reason` text NULL, `outcome` text NOT NULL, `effect` text NOT NULL, `error_code` text NULL, `args_preview` text NULL, `duration_ms` integer NULL, `created_at` text NOT NULL, `updated_at` text NOT NULL, `matched_read_ids` text NOT NULL DEFAULT '[]', PRIMARY KEY (`occurrence_id`, `seq`), CONSTRAINT `0` FOREIGN KEY (`instance_id`) REFERENCES `agent_instances` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (backend IN ('native','mcp')), CHECK (access IN ('read','write')), CHECK (decision IN ('allowed','denied')), CHECK (outcome IN ('running','ok','error','cancelled','denied','unknown')), CHECK (effect IN ('none','done','maybe')), CHECK (json_valid(matched_read_ids) AND json_type(matched_read_ids) = 'array'));
-- copy rows from old table "agent_instance_check_tool_calls" to new temporary table "new_agent_instance_check_tool_calls"
INSERT INTO `new_agent_instance_check_tool_calls` (`instance_id`, `occurrence_id`, `seq`, `tool_id`, `backend`, `mcp_server`, `access`, `decision`, `deny_reason`, `outcome`, `effect`, `error_code`, `args_preview`, `duration_ms`, `created_at`, `updated_at`) SELECT `instance_id`, `occurrence_id`, `seq`, `tool_id`, `backend`, `mcp_server`, `access`, `decision`, `deny_reason`, `outcome`, `effect`, `error_code`, `args_preview`, `duration_ms`, `created_at`, `updated_at` FROM `agent_instance_check_tool_calls`;
-- drop "agent_instance_check_tool_calls" table after copying rows
DROP TABLE `agent_instance_check_tool_calls`;
-- rename temporary table "new_agent_instance_check_tool_calls" to "agent_instance_check_tool_calls"
ALTER TABLE `new_agent_instance_check_tool_calls` RENAME TO `agent_instance_check_tool_calls`;
-- create index "idx_agent_instance_check_tool_calls_history" to table: "agent_instance_check_tool_calls"
CREATE INDEX `idx_agent_instance_check_tool_calls_history` ON `agent_instance_check_tool_calls` (`instance_id`, `created_at`);
-- create "agent_instance_proposal_dispositions" table
CREATE TABLE `agent_instance_proposal_dispositions` (`report_id` text NOT NULL, `proposal_index` integer NOT NULL, `instance_id` text NOT NULL, `state` text NOT NULL, `snoozed_until` text NULL, `actor` text NOT NULL, `updated_at` text NOT NULL, PRIMARY KEY (`report_id`, `proposal_index`), CONSTRAINT `0` FOREIGN KEY (`instance_id`) REFERENCES `agent_instances` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT `1` FOREIGN KEY (`report_id`) REFERENCES `agent_instance_reports` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (proposal_index >= 0), CHECK (state IN ('dismissed', 'snoozed')), CHECK (actor IN ('operator')), CHECK (
        (state = 'dismissed' AND snoozed_until IS NULL) OR
        (state = 'snoozed' AND snoozed_until IS NOT NULL AND length(trim(snoozed_until)) > 0)
    ));
-- create index "idx_agent_instance_proposal_dispositions_active" to table: "agent_instance_proposal_dispositions"
CREATE INDEX `idx_agent_instance_proposal_dispositions_active` ON `agent_instance_proposal_dispositions` (`instance_id`, `state`, `snoozed_until`);
-- create "agent_instance_check_previews" table
CREATE TABLE `agent_instance_check_previews` (`occurrence_id` text NULL, `instance_id` text NOT NULL, `triage_session_id` text NOT NULL DEFAULT '', `state` text NOT NULL, `result` text NOT NULL DEFAULT '', `reason` text NOT NULL DEFAULT '', `read_status` text NOT NULL DEFAULT '', `required_reads` text NOT NULL DEFAULT '[]', `unsatisfied_reads` text NOT NULL DEFAULT '[]', `read_evidence` text NOT NULL DEFAULT '[]', `preview_proposals` text NOT NULL DEFAULT '[]', `preview_summary` text NULL, `created_at` text NOT NULL, `expires_at` text NOT NULL, PRIMARY KEY (`occurrence_id`), CONSTRAINT `0` FOREIGN KEY (`instance_id`) REFERENCES `agent_instances` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (state IN ('running', 'finished')), CHECK (result IN ('', 'quiet', 'proposal', 'activity', 'failed', 'skipped')), CHECK (read_status IN ('', 'ok', 'incomplete_read', 'failed', 'skipped')), CHECK (json_valid(required_reads)), CHECK (json_valid(unsatisfied_reads)), CHECK (json_valid(read_evidence)), CHECK (json_valid(preview_proposals)));
-- create index "idx_agent_instance_check_previews_live_session" to table: "agent_instance_check_previews"
CREATE UNIQUE INDEX `idx_agent_instance_check_previews_live_session` ON `agent_instance_check_previews` (`triage_session_id`) WHERE state = 'running' AND triage_session_id <> '';
-- create index "idx_agent_instance_check_previews_live_instance" to table: "agent_instance_check_previews"
CREATE INDEX `idx_agent_instance_check_previews_live_instance` ON `agent_instance_check_previews` (`instance_id`, `state`);
-- create index "idx_agent_instance_check_previews_instance" to table: "agent_instance_check_previews"
CREATE INDEX `idx_agent_instance_check_previews_instance` ON `agent_instance_check_previews` (`instance_id`, `created_at` DESC);
-- create "agent_instance_job_read_status" table
CREATE TABLE `agent_instance_job_read_status` (`job_id` text NULL, `instance_id` text NOT NULL, `last_occurrence_id` text NOT NULL DEFAULT '', `last_run_id` text NOT NULL DEFAULT '', `last_checked_at` text NOT NULL DEFAULT '', `last_verified_at` text NOT NULL DEFAULT '', `last_read_status` text NOT NULL DEFAULT '', `last_error_code` text NOT NULL DEFAULT '', `unsatisfied_reads` text NOT NULL DEFAULT '[]', `updated_at` text NOT NULL, PRIMARY KEY (`job_id`), CONSTRAINT `0` FOREIGN KEY (`instance_id`) REFERENCES `agent_instances` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT `1` FOREIGN KEY (`job_id`) REFERENCES `automation_jobs` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (last_read_status IN ('', 'ok', 'briefing', 'incomplete_read', 'skipped', 'failed')), CHECK (json_valid(unsatisfied_reads)));
-- create index "idx_agent_instance_job_read_status_instance" to table: "agent_instance_job_read_status"
CREATE INDEX `idx_agent_instance_job_read_status_instance` ON `agent_instance_job_read_status` (`instance_id`, `updated_at` DESC);
-- enable back the enforcement of foreign-keys constraints
PRAGMA foreign_keys = on;
-- apply declarative trigger "agent_heartbeat_wake_events_workspace_insert_guard" on table "agent_heartbeat_wake_events"
-- +goose StatementBegin
CREATE TRIGGER agent_heartbeat_wake_events_workspace_insert_guard
BEFORE INSERT ON agent_heartbeat_wake_events
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN
	SELECT RAISE(ABORT, 'workspace not found');
END;
-- +goose StatementEnd
-- apply declarative trigger "agent_heartbeat_wake_events_workspace_update_guard" on table "agent_heartbeat_wake_events"
-- +goose StatementBegin
CREATE TRIGGER agent_heartbeat_wake_events_workspace_update_guard
BEFORE UPDATE OF workspace_id ON agent_heartbeat_wake_events
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN
	SELECT RAISE(ABORT, 'workspace not found');
END;
-- +goose StatementEnd
-- apply declarative trigger "automation_jobs_profile_owner_active" on table "automation_jobs"
-- +goose StatementBegin
CREATE TRIGGER automation_jobs_profile_owner_active BEFORE INSERT ON automation_jobs BEGIN
	SELECT CASE WHEN NOT EXISTS (SELECT 1 FROM profiles WHERE id = NEW.profile_id AND state = 'active') THEN RAISE(ABORT, 'profile_archived') END;
	SELECT CASE WHEN EXISTS (SELECT 1 FROM profile_lifecycle_ops WHERE profile_id = NEW.profile_id AND status <> 'done') THEN RAISE(ABORT, 'profile_unavailable') END;
END;
-- +goose StatementEnd
-- apply declarative trigger "automation_jobs_profile_owner_immutable" on table "automation_jobs"
-- +goose StatementBegin
CREATE TRIGGER automation_jobs_profile_owner_immutable BEFORE UPDATE OF profile_id ON automation_jobs
WHEN NEW.profile_id <> OLD.profile_id BEGIN SELECT RAISE(ABORT, 'profile_owner_immutable'); END;
-- +goose StatementEnd
-- apply declarative trigger "automation_watch_events_after_insert" on table "automation_runs"
-- +goose StatementBegin
CREATE TRIGGER automation_watch_events_after_insert
AFTER INSERT ON automation_runs
WHEN NEW.status IN ('completed', 'failed')
BEGIN
	INSERT INTO automation_watch_events (
		run_id, job_id, trigger_id, session_id, status, attempt,
		started_at, ended_at, error, agent_name, workspace_id, retry_json
	) VALUES (
		NEW.id,
		COALESCE(NEW.job_id, ''),
		COALESCE(NEW.trigger_id, ''),
		COALESCE(NEW.session_id, ''),
		NEW.status,
		NEW.attempt,
		NEW.started_at,
		NEW.ended_at,
		COALESCE(NEW.error, ''),
		COALESCE(
			(SELECT agent_name FROM automation_jobs WHERE id = NEW.job_id),
			(SELECT agent_name FROM automation_triggers WHERE id = NEW.trigger_id),
			''
		),
		COALESCE(
			NULLIF((SELECT workspace_id FROM automation_jobs WHERE id = NEW.job_id), ''),
			NULLIF((SELECT workspace_id FROM automation_triggers WHERE id = NEW.trigger_id), ''),
			NULLIF((SELECT workspace_id FROM loop_runs WHERE id = NEW.loop_run_id), ''),
			NULLIF((SELECT loop_workspace_id FROM automation_jobs WHERE id = NEW.job_id), ''),
			NULLIF((SELECT loop_workspace_id FROM automation_triggers WHERE id = NEW.trigger_id), ''),
			''
		),
		COALESCE(
			(SELECT retry FROM automation_jobs WHERE id = NEW.job_id),
			(SELECT retry FROM automation_triggers WHERE id = NEW.trigger_id),
			''
		)
	);
END;
-- +goose StatementEnd
-- apply declarative trigger "automation_watch_events_after_terminal_update" on table "automation_runs"
-- +goose StatementBegin
CREATE TRIGGER automation_watch_events_after_terminal_update
AFTER UPDATE OF status ON automation_runs
WHEN NEW.status IN ('completed', 'failed') AND OLD.status NOT IN ('completed', 'failed')
BEGIN
	INSERT INTO automation_watch_events (
		run_id, job_id, trigger_id, session_id, status, attempt,
		started_at, ended_at, error, agent_name, workspace_id, retry_json
	) VALUES (
		NEW.id,
		COALESCE(NEW.job_id, ''),
		COALESCE(NEW.trigger_id, ''),
		COALESCE(NEW.session_id, ''),
		NEW.status,
		NEW.attempt,
		NEW.started_at,
		NEW.ended_at,
		COALESCE(NEW.error, ''),
		COALESCE(
			(SELECT agent_name FROM automation_jobs WHERE id = NEW.job_id),
			(SELECT agent_name FROM automation_triggers WHERE id = NEW.trigger_id),
			''
		),
		COALESCE(
			NULLIF((SELECT workspace_id FROM automation_jobs WHERE id = NEW.job_id), ''),
			NULLIF((SELECT workspace_id FROM automation_triggers WHERE id = NEW.trigger_id), ''),
			NULLIF((SELECT workspace_id FROM loop_runs WHERE id = NEW.loop_run_id), ''),
			NULLIF((SELECT loop_workspace_id FROM automation_jobs WHERE id = NEW.job_id), ''),
			NULLIF((SELECT loop_workspace_id FROM automation_triggers WHERE id = NEW.trigger_id), ''),
			''
		),
		COALESCE(
			(SELECT retry FROM automation_jobs WHERE id = NEW.job_id),
			(SELECT retry FROM automation_triggers WHERE id = NEW.trigger_id),
			''
		)
	);
END;
-- +goose StatementEnd
-- apply declarative trigger "workspace_scope_cleanup_after_delete" on table "workspaces"
-- +goose StatementBegin
CREATE TRIGGER workspace_scope_cleanup_after_delete
AFTER DELETE ON workspaces
BEGIN
    DELETE FROM attention_workspace_mutes WHERE workspace_id = OLD.id;
    DELETE FROM tool_approval_pending WHERE workspace_id = OLD.id;
	DELETE FROM loop_ui_annotations WHERE workspace_id = OLD.id;
	DELETE FROM loop_session_bindings WHERE workspace_id = OLD.id;
	DELETE FROM loop_run_events WHERE workspace_id = OLD.id;
	DELETE FROM loop_executions WHERE workspace_id = OLD.id;
	DELETE FROM loop_runs WHERE workspace_id = OLD.id;
	DELETE FROM loop_goal_session_outbox WHERE workspace_id = OLD.id;
	DELETE FROM loop_session_cleanup WHERE workspace_id = OLD.id;
	DELETE FROM loop_admission_claims WHERE workspace_id = OLD.id;
	DELETE FROM loop_node_lane_pauses WHERE workspace_id = OLD.id;
	DELETE FROM loop_node_amendments WHERE workspace_id = OLD.id;
	DELETE FROM loop_timetravel_ops WHERE workspace_id = OLD.id;
	DELETE FROM loop_requests WHERE workspace_id = OLD.id;
	DELETE FROM loop_gate_decisions WHERE workspace_id = OLD.id;
	DELETE FROM loop_definition_snapshots WHERE workspace_id = OLD.id;
	DELETE FROM loop_config WHERE workspace_id = OLD.id;
	DELETE FROM agent_heartbeat_wake_events WHERE workspace_id = OLD.id;
	DELETE FROM agent_heartbeat_wake_state WHERE workspace_id = OLD.id;
	DELETE FROM agent_heartbeat_revisions WHERE workspace_id = OLD.id;
	DELETE FROM agent_heartbeat_snapshots WHERE workspace_id = OLD.id;
	DELETE FROM agent_soul_revisions WHERE workspace_id = OLD.id;
	DELETE FROM agent_soul_snapshots WHERE workspace_id = OLD.id;
	DELETE FROM session_folders WHERE workspace_id = OLD.id;
	DELETE FROM workspace_placements WHERE workspace_id = OLD.id;
	DELETE FROM session_health WHERE workspace_id = OLD.id;
	DELETE FROM session_derivations WHERE workspace_id = OLD.id;
	DELETE FROM sessions WHERE workspace_id = OLD.id;
	DELETE FROM token_usage_daily WHERE workspace_id = OLD.id;
	INSERT OR IGNORE INTO telemetry_deleted_scopes(kind, scope_id) VALUES ('workspace', OLD.id);
	DELETE FROM tool_approval_grants WHERE workspace_id = OLD.id;
	DELETE FROM dead_entities WHERE workspace_id = OLD.id;
	DELETE FROM notification_cursors WHERE workspace_id = OLD.id;
	DELETE FROM skill_exposures WHERE workspace_id = OLD.id;
END;
-- +goose StatementEnd
