-- +goose Up
-- disable the enforcement of foreign-keys constraints
PRAGMA foreign_keys = off;
-- create "new_automation_triggers" table
CREATE TABLE `new_automation_triggers` (`grant_ceiling` text NOT NULL DEFAULT '', `id` text NULL, `profile_id` text NOT NULL, `scope` text NOT NULL, `name` text NOT NULL, `agent_name` text NOT NULL, `workspace_id` text NULL, `prompt` text NOT NULL, `event` text NOT NULL, `filter` text NULL, `filter_rules_json` text NOT NULL DEFAULT '[]', `template_id` text NOT NULL DEFAULT '', `template_config_json` text NOT NULL DEFAULT '', `enabled` boolean NOT NULL DEFAULT 1, `retry` text NOT NULL, `fire_limit` text NOT NULL, `source` text NOT NULL DEFAULT 'dynamic', `webhook_id` text NULL, `endpoint_slug` text NULL, `webhook_secret_ref` text NULL, `target_kind` text NOT NULL DEFAULT 'agent', `target_instance_scope` text NOT NULL DEFAULT '', `loop_workspace_id` text NULL, `loop_name` text NULL, `loop_inputs` text NULL, `loop_input_mapping` text NULL, `loop_input_command` text NULL, `created_at` text NOT NULL, `updated_at` text NOT NULL, PRIMARY KEY (`id`), CONSTRAINT `0` FOREIGN KEY (`loop_workspace_id`) REFERENCES `workspaces` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT `1` FOREIGN KEY (`workspace_id`) REFERENCES `workspaces` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT `2` FOREIGN KEY (`profile_id`) REFERENCES `profiles` (`id`) ON UPDATE NO ACTION ON DELETE NO ACTION, CHECK (scope IN ('global', 'workspace')), CHECK (json_valid(filter_rules_json)), CHECK (target_kind IN ('agent', 'loop', 'agent_instance')), CHECK (
			(scope = 'global' AND workspace_id IS NULL) OR
			(scope = 'workspace' AND workspace_id IS NOT NULL)
		));
-- copy rows from old table "automation_triggers" to new temporary table "new_automation_triggers"
INSERT INTO `new_automation_triggers` (`grant_ceiling`, `id`, `profile_id`, `scope`, `name`, `agent_name`, `workspace_id`, `prompt`, `event`, `filter`, `enabled`, `retry`, `fire_limit`, `source`, `webhook_id`, `endpoint_slug`, `webhook_secret_ref`, `target_kind`, `target_instance_scope`, `loop_workspace_id`, `loop_name`, `loop_inputs`, `loop_input_mapping`, `loop_input_command`, `created_at`, `updated_at`) SELECT `grant_ceiling`, `id`, `profile_id`, `scope`, `name`, `agent_name`, `workspace_id`, `prompt`, `event`, `filter`, `enabled`, `retry`, `fire_limit`, `source`, `webhook_id`, `endpoint_slug`, `webhook_secret_ref`, `target_kind`, `target_instance_scope`, `loop_workspace_id`, `loop_name`, `loop_inputs`, `loop_input_mapping`, `loop_input_command`, `created_at`, `updated_at` FROM `automation_triggers`;
-- drop trigger "automation_jobs_profile_owner_active" before applying its declarative change
DROP TRIGGER IF EXISTS `automation_jobs_profile_owner_active`;
-- drop trigger "automation_jobs_profile_owner_immutable" before applying its declarative change
DROP TRIGGER IF EXISTS `automation_jobs_profile_owner_immutable`;
-- drop trigger "automation_triggers_profile_owner_active" before applying its declarative change
DROP TRIGGER IF EXISTS `automation_triggers_profile_owner_active`;
-- drop trigger "automation_triggers_profile_owner_immutable" before applying its declarative change
DROP TRIGGER IF EXISTS `automation_triggers_profile_owner_immutable`;
-- drop trigger "automation_watch_events_after_insert" before applying its declarative change
DROP TRIGGER IF EXISTS `automation_watch_events_after_insert`;
-- drop trigger "automation_watch_events_after_terminal_update" before applying its declarative change
DROP TRIGGER IF EXISTS `automation_watch_events_after_terminal_update`;
-- drop "automation_triggers" table after copying rows
DROP TABLE `automation_triggers`;
-- rename temporary table "new_automation_triggers" to "automation_triggers"
ALTER TABLE `new_automation_triggers` RENAME TO `automation_triggers`;
-- create index "idx_automation_triggers_enabled" to table: "automation_triggers"
CREATE INDEX `idx_automation_triggers_enabled` ON `automation_triggers` (`enabled`);
-- create index "idx_automation_triggers_event" to table: "automation_triggers"
CREATE INDEX `idx_automation_triggers_event` ON `automation_triggers` (`event`);
-- create index "idx_automation_triggers_profile" to table: "automation_triggers"
CREATE INDEX `idx_automation_triggers_profile` ON `automation_triggers` (`profile_id`, `id`);
-- create index "idx_automation_triggers_loop_target" to table: "automation_triggers"
CREATE INDEX `idx_automation_triggers_loop_target` ON `automation_triggers` (`loop_name`, `loop_workspace_id`) WHERE target_kind = 'loop';
-- create index "uq_automation_triggers_global_name" to table: "automation_triggers"
CREATE UNIQUE INDEX `uq_automation_triggers_global_name` ON `automation_triggers` (`name`) WHERE scope = 'global';
-- create index "uq_automation_triggers_webhook_id" to table: "automation_triggers"
CREATE UNIQUE INDEX `uq_automation_triggers_webhook_id` ON `automation_triggers` (`webhook_id`) WHERE webhook_id IS NOT NULL;
-- create index "uq_automation_triggers_workspace_name" to table: "automation_triggers"
CREATE UNIQUE INDEX `uq_automation_triggers_workspace_name` ON `automation_triggers` (`workspace_id`, `name`) WHERE scope = 'workspace';
-- create "new_automation_jobs" table
CREATE TABLE `new_automation_jobs` (`id` text NULL, `profile_id` text NOT NULL, `scope` text NOT NULL, `name` text NOT NULL, `agent_name` text NOT NULL, `workspace_id` text NULL, `prompt` text NOT NULL, `schedule` text NULL, `task` text NULL, `enabled` boolean NOT NULL DEFAULT 1, `retry` text NOT NULL, `fire_limit` text NOT NULL, `source` text NOT NULL DEFAULT 'dynamic', `target_kind` text NOT NULL DEFAULT 'agent', `loop_workspace_id` text NULL, `loop_name` text NULL, `loop_inputs` text NULL, `loop_input_mapping` text NULL, `loop_input_command` text NULL, `created_at` text NOT NULL, `updated_at` text NOT NULL, `grant_ceiling` text NOT NULL DEFAULT '', `target_instance_scope` text NOT NULL DEFAULT '', `expires_at` text NULL, `delivery_mode` text NOT NULL DEFAULT 'check', `respect_quiet_window` integer NOT NULL DEFAULT 1, `required_reads` text NOT NULL DEFAULT '[]', `failure_limit` integer NOT NULL DEFAULT 0, `authored_by` text NOT NULL DEFAULT '', `author_level` text NOT NULL DEFAULT '', `author_words_json` text NOT NULL DEFAULT '', `author_instance_id` text NOT NULL DEFAULT '', `precheck_json` text NOT NULL DEFAULT 'null', PRIMARY KEY (`id`), CONSTRAINT `0` FOREIGN KEY (`loop_workspace_id`) REFERENCES `workspaces` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT `1` FOREIGN KEY (`workspace_id`) REFERENCES `workspaces` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT `2` FOREIGN KEY (`profile_id`) REFERENCES `profiles` (`id`) ON UPDATE NO ACTION ON DELETE NO ACTION, CHECK (scope IN ('global', 'workspace')), CHECK (target_kind IN ('agent', 'loop', 'agent_instance')), CHECK (delivery_mode IN ('check', 'report_always', 'act')), CHECK (respect_quiet_window IN (0, 1)), CHECK (json_valid(required_reads) AND json_type(required_reads) = 'array'), CHECK (failure_limit >= 0), CHECK (authored_by IN ('', 'operator', 'agent', 'config', 'package')), CHECK (author_level IN ('', 'deny-all', 'approve-reads', 'approve-edits', 'auto', 'approve-all')), CHECK (author_words_json = '' OR json_valid(author_words_json)), CHECK (json_valid(precheck_json)), CHECK (delivery_mode <> 'act' OR (
			authored_by <> '' AND author_words_json <> '' AND (authored_by <> 'agent' OR author_level <> '')
		)), CHECK (
			(scope = 'global' AND workspace_id IS NULL) OR
			(scope = 'workspace' AND workspace_id IS NOT NULL)
		));
-- copy rows from old table "automation_jobs" to new temporary table "new_automation_jobs"
INSERT INTO `new_automation_jobs` (`id`, `profile_id`, `scope`, `name`, `agent_name`, `workspace_id`, `prompt`, `schedule`, `task`, `enabled`, `retry`, `fire_limit`, `source`, `target_kind`, `loop_workspace_id`, `loop_name`, `loop_inputs`, `loop_input_mapping`, `loop_input_command`, `created_at`, `updated_at`, `grant_ceiling`, `target_instance_scope`, `expires_at`, `delivery_mode`, `respect_quiet_window`, `required_reads`, `failure_limit`, `authored_by`, `author_level`, `author_words_json`, `author_instance_id`) SELECT `id`, `profile_id`, `scope`, `name`, `agent_name`, `workspace_id`, `prompt`, `schedule`, `task`, `enabled`, `retry`, `fire_limit`, `source`, `target_kind`, `loop_workspace_id`, `loop_name`, `loop_inputs`, `loop_input_mapping`, `loop_input_command`, `created_at`, `updated_at`, `grant_ceiling`, `target_instance_scope`, `expires_at`, `delivery_mode`, `respect_quiet_window`, `required_reads`, `failure_limit`, `authored_by`, `author_level`, `author_words_json`, `author_instance_id` FROM `automation_jobs`;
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
-- create "automation_prechecks" table
CREATE TABLE `automation_prechecks` (`owner_kind` text NOT NULL, `owner_id` text NOT NULL, `change_key` text NOT NULL DEFAULT '', `ref_digest` text NOT NULL, `generation` integer NOT NULL DEFAULT 0, `state` text NOT NULL DEFAULT '', `pending_state` text NOT NULL DEFAULT '', `pending_items_json` text NOT NULL DEFAULT '', `pending_run_id` text NOT NULL DEFAULT '', `pending_receipt` text NOT NULL DEFAULT '', `last_checked_at` text NOT NULL DEFAULT '', `last_changed_at` text NOT NULL DEFAULT '', `failure_streak` integer NOT NULL DEFAULT 0, `last_error_code` text NOT NULL DEFAULT '', `next_check_at` text NOT NULL DEFAULT '', PRIMARY KEY (`owner_kind`, `owner_id`), CHECK (owner_kind IN ('job','trigger')));
-- create index "automation_precheck_run" to table: "automation_prechecks"
CREATE INDEX `automation_precheck_run` ON `automation_prechecks` (`pending_run_id`) WHERE pending_run_id <> '';
-- create "automation_change_effects" table
CREATE TABLE `automation_change_effects` (`job_id` text NOT NULL, `change_key` text NOT NULL, `effect_digest` text NOT NULL, `run_id` text NOT NULL, `tool_id` text NOT NULL, `target` text NOT NULL, `state` text NOT NULL, `result_json` text NOT NULL DEFAULT '', `at` text NOT NULL, PRIMARY KEY (`job_id`, `change_key`, `effect_digest`), CHECK (state IN ('sent','confirmed')));
-- create "automation_discarded_events" table
CREATE TABLE `automation_discarded_events` (`id` text NULL, `trigger_id` text NOT NULL DEFAULT '', `job_id` text NOT NULL DEFAULT '', `delivery_id` text NOT NULL, `rule_index` integer NOT NULL, `title` text NOT NULL, `summary` text NOT NULL, `content_digest` text NOT NULL, `routing_json` text NOT NULL, `payload` blob NOT NULL, `replay_run_id` text NOT NULL DEFAULT '', `at` text NOT NULL, PRIMARY KEY (`id`), CHECK ((job_id = '') <> (trigger_id = '')));
-- create index "automation_discarded_events_job_id_trigger_id_delivery_id" to table: "automation_discarded_events"
CREATE UNIQUE INDEX `automation_discarded_events_job_id_trigger_id_delivery_id` ON `automation_discarded_events` (`job_id`, `trigger_id`, `delivery_id`);
-- create index "automation_discarded_owner" to table: "automation_discarded_events"
CREATE INDEX `automation_discarded_owner` ON `automation_discarded_events` (`job_id`, `trigger_id`, `at` DESC, `id` DESC);
-- create index "automation_discarded_expiry" to table: "automation_discarded_events"
CREATE INDEX `automation_discarded_expiry` ON `automation_discarded_events` (`at`);
-- enable back the enforcement of foreign-keys constraints
PRAGMA foreign_keys = on;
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
-- apply declarative trigger "automation_triggers_profile_owner_active" on table "automation_triggers"
-- +goose StatementBegin
CREATE TRIGGER automation_triggers_profile_owner_active BEFORE INSERT ON automation_triggers BEGIN
	SELECT CASE WHEN NOT EXISTS (SELECT 1 FROM profiles WHERE id = NEW.profile_id AND state = 'active') THEN RAISE(ABORT, 'profile_archived') END;
	SELECT CASE WHEN EXISTS (SELECT 1 FROM profile_lifecycle_ops WHERE profile_id = NEW.profile_id AND status <> 'done') THEN RAISE(ABORT, 'profile_unavailable') END;
END;
-- +goose StatementEnd
-- apply declarative trigger "automation_triggers_profile_owner_immutable" on table "automation_triggers"
-- +goose StatementBegin
CREATE TRIGGER automation_triggers_profile_owner_immutable BEFORE UPDATE OF profile_id ON automation_triggers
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
-- apply declarative trigger "automation_precheck_change_job" on table "automation_jobs"
-- +goose StatementBegin
CREATE TRIGGER automation_precheck_change_job
AFTER UPDATE OF precheck_json ON automation_jobs
WHEN OLD.precheck_json <> NEW.precheck_json
BEGIN
    DELETE FROM automation_change_effects WHERE job_id = OLD.id;
    DELETE FROM automation_prechecks WHERE owner_kind = 'job' AND owner_id = OLD.id;
END;
-- +goose StatementEnd
-- apply declarative trigger "automation_precheck_change_resource_job" on table "resource_records"
-- +goose StatementBegin
CREATE TRIGGER automation_precheck_change_resource_job
AFTER UPDATE OF spec_json ON resource_records
WHEN OLD.kind = 'automation.job'
  AND json_extract(OLD.spec_json, '$.precheck') IS NOT json_extract(NEW.spec_json, '$.precheck')
BEGIN
    DELETE FROM automation_change_effects WHERE job_id = OLD.id;
    DELETE FROM automation_prechecks WHERE owner_kind = 'job' AND owner_id = OLD.id;
END;
-- +goose StatementEnd
-- apply declarative trigger "automation_precheck_commit" on table "automation_prechecks"
-- +goose StatementBegin
CREATE TRIGGER automation_precheck_commit
AFTER UPDATE OF pending_receipt ON automation_prechecks
WHEN NEW.owner_kind = 'job' AND NEW.pending_receipt <> '' AND NEW.pending_receipt = NEW.pending_run_id
BEGIN
    DELETE FROM automation_change_effects WHERE job_id = NEW.owner_id AND change_key = NEW.change_key;
    UPDATE automation_prechecks SET state = pending_state, pending_state = '', pending_items_json = '',
        pending_run_id = '', pending_receipt = '', change_key = ''
    WHERE owner_kind = 'job' AND owner_id = NEW.owner_id;
END;
-- +goose StatementEnd
-- apply declarative trigger "automation_precheck_delete_job" on table "automation_jobs"
-- +goose StatementBegin
CREATE TRIGGER automation_precheck_delete_job
AFTER DELETE ON automation_jobs
BEGIN
    DELETE FROM automation_change_effects WHERE job_id = OLD.id;
    DELETE FROM automation_prechecks WHERE owner_kind = 'job' AND owner_id = OLD.id;
    DELETE FROM automation_discarded_events WHERE job_id = OLD.id;
END;
-- +goose StatementEnd
-- apply declarative trigger "automation_precheck_delete_resource_job" on table "resource_records"
-- +goose StatementBegin
CREATE TRIGGER automation_precheck_delete_resource_job
AFTER DELETE ON resource_records WHEN OLD.kind = 'automation.job'
BEGIN
    DELETE FROM automation_change_effects WHERE job_id = OLD.id;
    DELETE FROM automation_prechecks WHERE owner_kind = 'job' AND owner_id = OLD.id;
    DELETE FROM automation_discarded_events WHERE job_id = OLD.id;
END;
-- +goose StatementEnd
-- apply declarative trigger "automation_precheck_delete_resource_trigger" on table "resource_records"
-- +goose StatementBegin
CREATE TRIGGER automation_precheck_delete_resource_trigger
AFTER DELETE ON resource_records WHEN OLD.kind = 'automation.trigger'
BEGIN
    DELETE FROM automation_prechecks WHERE owner_kind = 'trigger' AND owner_id = OLD.id;
    DELETE FROM automation_discarded_events WHERE trigger_id = OLD.id;
END;
-- +goose StatementEnd
-- apply declarative trigger "automation_precheck_delete_trigger" on table "automation_triggers"
-- +goose StatementBegin
CREATE TRIGGER automation_precheck_delete_trigger
AFTER DELETE ON automation_triggers
BEGIN
    DELETE FROM automation_prechecks WHERE owner_kind = 'trigger' AND owner_id = OLD.id;
    DELETE FROM automation_discarded_events WHERE trigger_id = OLD.id;
END;
-- +goose StatementEnd
-- apply declarative trigger "automation_precheck_loop_receipt" on table "loop_runs"
-- +goose StatementBegin
CREATE TRIGGER automation_precheck_loop_receipt
AFTER INSERT ON loop_runs
WHEN json_extract(NEW.start_metadata_json,'$.automation_run_id') IS NOT NULL
BEGIN
    UPDATE automation_runs SET loop_run_id = NEW.id
    WHERE id = json_extract(NEW.start_metadata_json,'$.automation_run_id')
      AND profile_id = NEW.profile_id AND status IN ('scheduled','running')
      AND loop_run_id IS NULL AND ((trigger_id IS NOT NULL AND fire_id LIKE 'source:%') OR EXISTS (
          SELECT 1 FROM automation_prechecks p WHERE p.pending_run_id = automation_runs.id
          AND p.owner_kind = 'job' AND p.owner_id = automation_runs.job_id
      ));
END;
-- +goose StatementEnd
-- apply declarative trigger "automation_precheck_run_receipt" on table "automation_runs"
-- +goose StatementBegin
CREATE TRIGGER automation_precheck_run_receipt
AFTER UPDATE OF status, metadata_json, loop_run_id ON automation_runs
WHEN NEW.job_id IS NOT NULL AND (NEW.status = 'completed' OR NEW.loop_run_id IS NOT NULL
    OR json_extract(NEW.metadata_json,'$.instance_event_id') <> '')
BEGIN
    UPDATE automation_prechecks SET pending_receipt = NEW.id
    WHERE owner_kind = 'job' AND owner_id = NEW.job_id AND pending_run_id = NEW.id;
END;
-- +goose StatementEnd
