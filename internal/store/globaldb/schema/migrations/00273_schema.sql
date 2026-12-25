-- +goose Up
-- disable the enforcement of foreign-keys constraints
PRAGMA foreign_keys = off;
-- create "new_automation_jobs" table
CREATE TABLE `new_automation_jobs` (`id` text NULL, `profile_id` text NOT NULL, `scope` text NOT NULL, `name` text NOT NULL, `agent_name` text NOT NULL, `workspace_id` text NULL, `prompt` text NOT NULL, `schedule` text NULL, `task` text NULL, `enabled` boolean NOT NULL DEFAULT 1, `retry` text NOT NULL, `fire_limit` text NOT NULL, `source` text NOT NULL DEFAULT 'dynamic', `target_kind` text NOT NULL DEFAULT 'agent', `loop_workspace_id` text NULL, `loop_name` text NULL, `loop_inputs` text NULL, `loop_input_mapping` text NULL, `loop_input_command` text NULL, `created_at` text NOT NULL, `updated_at` text NOT NULL, `grant_ceiling` text NOT NULL DEFAULT '', `target_instance_scope` text NOT NULL DEFAULT '', `expires_at` text NULL, `delivery_mode` text NOT NULL DEFAULT 'check', `respect_quiet_window` integer NOT NULL DEFAULT 1, `required_reads` text NOT NULL DEFAULT '[]', `failure_limit` integer NOT NULL DEFAULT 0, PRIMARY KEY (`id`), CONSTRAINT `0` FOREIGN KEY (`loop_workspace_id`) REFERENCES `workspaces` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT `1` FOREIGN KEY (`workspace_id`) REFERENCES `workspaces` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT `2` FOREIGN KEY (`profile_id`) REFERENCES `profiles` (`id`) ON UPDATE NO ACTION ON DELETE NO ACTION, CHECK (scope IN ('global', 'workspace')), CHECK (target_kind IN ('agent', 'loop', 'agent_instance')), CHECK (delivery_mode IN ('check', 'report_always')), CHECK (respect_quiet_window IN (0, 1)), CHECK (json_valid(required_reads) AND json_type(required_reads) = 'array'), CHECK (failure_limit >= 0), CHECK (
			(scope = 'global' AND workspace_id IS NULL) OR
			(scope = 'workspace' AND workspace_id IS NOT NULL)
		));
-- copy rows from old table "automation_jobs" to new temporary table "new_automation_jobs"
INSERT INTO `new_automation_jobs` (`id`, `profile_id`, `scope`, `name`, `agent_name`, `workspace_id`, `prompt`, `schedule`, `task`, `enabled`, `retry`, `fire_limit`, `source`, `target_kind`, `loop_workspace_id`, `loop_name`, `loop_inputs`, `loop_input_mapping`, `loop_input_command`, `created_at`, `updated_at`, `grant_ceiling`, `target_instance_scope`, `expires_at`, `delivery_mode`, `respect_quiet_window`, `required_reads`) SELECT `id`, `profile_id`, `scope`, `name`, `agent_name`, `workspace_id`, `prompt`, `schedule`, `task`, `enabled`, `retry`, `fire_limit`, `source`, `target_kind`, `loop_workspace_id`, `loop_name`, `loop_inputs`, `loop_input_mapping`, `loop_input_command`, `created_at`, `updated_at`, `grant_ceiling`, `target_instance_scope`, `expires_at`, `delivery_mode`, `respect_quiet_window`, `required_reads` FROM `automation_jobs`;
-- drop trigger "automation_jobs_profile_owner_active" before applying its declarative change
DROP TRIGGER IF EXISTS `automation_jobs_profile_owner_active`;
-- drop trigger "automation_jobs_profile_owner_immutable" before applying its declarative change
DROP TRIGGER IF EXISTS `automation_jobs_profile_owner_immutable`;
-- drop trigger "automation_watch_events_after_insert" before applying its declarative change
DROP TRIGGER IF EXISTS `automation_watch_events_after_insert`;
-- drop trigger "automation_watch_events_after_terminal_update" before applying its declarative change
DROP TRIGGER IF EXISTS `automation_watch_events_after_terminal_update`;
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
