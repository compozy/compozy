-- +goose Up
-- disable the enforcement of foreign-keys constraints
PRAGMA foreign_keys = off;
-- create "new_automation_suggestions" table
CREATE TABLE `new_automation_suggestions` (`id` text NULL, `profile_id` text NOT NULL, `workspace_id` text NULL, `source` text NOT NULL, `dedup_key` text NOT NULL, `status` text NOT NULL, `payload` text NOT NULL, `created_at` text NOT NULL, `resolved_at` text NULL, `evidence_json` text NOT NULL DEFAULT '[]', PRIMARY KEY (`id`), CONSTRAINT `0` FOREIGN KEY (`workspace_id`) REFERENCES `workspaces` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT `1` FOREIGN KEY (`profile_id`) REFERENCES `profiles` (`id`) ON UPDATE NO ACTION ON DELETE NO ACTION, CHECK (source IN ('catalog', 'usage', 'integration')), CHECK (status IN ('pending', 'accepted', 'dismissed')), CHECK (json_valid(payload) AND json_type(payload) = 'object'), CHECK (json_valid(evidence_json) AND json_type(evidence_json) = 'array'), CHECK (
			(status = 'pending' AND resolved_at IS NULL) OR
			(status IN ('accepted', 'dismissed') AND resolved_at IS NOT NULL)
		));
-- copy rows from old table "automation_suggestions" to new temporary table "new_automation_suggestions"
INSERT INTO `new_automation_suggestions` (`id`, `profile_id`, `workspace_id`, `source`, `dedup_key`, `status`, `payload`, `created_at`, `resolved_at`) SELECT `id`, `profile_id`, `workspace_id`, `source`, `dedup_key`, `status`, `payload`, `created_at`, `resolved_at` FROM `automation_suggestions`;
-- drop trigger "agent_instances_workspace_insert_guard" before applying its declarative change
DROP TRIGGER IF EXISTS `agent_instances_workspace_insert_guard`;
-- drop trigger "agent_instances_workspace_update_guard" before applying its declarative change
DROP TRIGGER IF EXISTS `agent_instances_workspace_update_guard`;
-- drop trigger "automation_jobs_profile_owner_active" before applying its declarative change
DROP TRIGGER IF EXISTS `automation_jobs_profile_owner_active`;
-- drop trigger "automation_jobs_profile_owner_immutable" before applying its declarative change
DROP TRIGGER IF EXISTS `automation_jobs_profile_owner_immutable`;
-- drop trigger "automation_suggestions_profile_owner_active" before applying its declarative change
DROP TRIGGER IF EXISTS `automation_suggestions_profile_owner_active`;
-- drop trigger "automation_suggestions_profile_owner_immutable" before applying its declarative change
DROP TRIGGER IF EXISTS `automation_suggestions_profile_owner_immutable`;
-- drop trigger "automation_watch_events_after_insert" before applying its declarative change
DROP TRIGGER IF EXISTS `automation_watch_events_after_insert`;
-- drop trigger "automation_watch_events_after_terminal_update" before applying its declarative change
DROP TRIGGER IF EXISTS `automation_watch_events_after_terminal_update`;
-- drop trigger "tool_approval_pending_profile_owner_active" before applying its declarative change
DROP TRIGGER IF EXISTS `tool_approval_pending_profile_owner_active`;
-- drop trigger "tool_approval_pending_profile_owner_immutable" before applying its declarative change
DROP TRIGGER IF EXISTS `tool_approval_pending_profile_owner_immutable`;
-- drop trigger "tool_approval_pending_workspace_insert_guard" before applying its declarative change
DROP TRIGGER IF EXISTS `tool_approval_pending_workspace_insert_guard`;
-- drop trigger "tool_approval_pending_workspace_update_guard" before applying its declarative change
DROP TRIGGER IF EXISTS `tool_approval_pending_workspace_update_guard`;
-- drop trigger "workspace_scope_cleanup_after_delete" before applying its declarative change
DROP TRIGGER IF EXISTS `workspace_scope_cleanup_after_delete`;
-- drop "automation_suggestions" table after copying rows
DROP TABLE `automation_suggestions`;
-- rename temporary table "new_automation_suggestions" to "automation_suggestions"
ALTER TABLE `new_automation_suggestions` RENAME TO `automation_suggestions`;
-- create index "idx_automation_suggestions_profile_workspace_status" to table: "automation_suggestions"
CREATE INDEX `idx_automation_suggestions_profile_workspace_status` ON `automation_suggestions` (`profile_id`, `workspace_id`, `status`, `created_at`, `id`);
-- create index "automation_suggestions_profile_workspace_dedup_key" to table: "automation_suggestions"
CREATE UNIQUE INDEX `automation_suggestions_profile_workspace_dedup_key` ON `automation_suggestions` (`profile_id`, `workspace_id`, `dedup_key`);
-- add column "queue_session_id" to table: "automation_runs"
ALTER TABLE `automation_runs` ADD COLUMN `queue_session_id` text NULL;
-- add column "queue_message_id" to table: "automation_runs"
ALTER TABLE `automation_runs` ADD COLUMN `queue_message_id` text NULL;
-- add column "turn_id" to table: "automation_runs"
ALTER TABLE `automation_runs` ADD COLUMN `turn_id` text NULL;
-- create "new_tool_approval_pending" table
CREATE TABLE `new_tool_approval_pending` (`approval_id` text NOT NULL, `profile_id` text NOT NULL, `workspace_id` text NULL, `invocation_id` text NOT NULL, `target_kind` text NOT NULL, `tool_id` text NULL, `target_json` text NOT NULL DEFAULT '{}', `command_id` text NULL, `args_json` text NOT NULL, `approval_status` text NOT NULL, `execution_status` text NULL, `result_json` text NULL, `error_json` text NULL, `requested_at` integer NOT NULL, `expires_at` integer NOT NULL, `resolved_at` integer NULL, `executed_at` integer NULL, `resume_fence` integer NOT NULL DEFAULT 0, `session_id` text NULL, `instance_id` text NULL, `origin` text NOT NULL DEFAULT 'palette', `executor_key` text NOT NULL DEFAULT '', `request_digest` text NOT NULL DEFAULT '', `input_digest` text NOT NULL DEFAULT '', `original_args_json` text NULL, `editable_json` text NOT NULL DEFAULT '[]', `decided_by` text NOT NULL DEFAULT '', `decision_note` text NOT NULL DEFAULT '', `dispatch_started_at` integer NULL, `grant_state` text NULL, `grant_expires_at` integer NULL, `wake_state` text NOT NULL DEFAULT 'none', `wake_session_id` text NULL, PRIMARY KEY (`approval_id`), CONSTRAINT `0` FOREIGN KEY (`instance_id`) REFERENCES `agent_instances` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT `1` FOREIGN KEY (`profile_id`) REFERENCES `profiles` (`id`) ON UPDATE NO ACTION ON DELETE NO ACTION, CHECK (approval_id LIKE 'apr_%'), CHECK (trim(invocation_id) <> ''), CHECK (target_kind IN ('tool', 'client_op', 'navigate', 'view', 'provider_action')), CHECK (json_valid(target_json)), CHECK (json_valid(args_json)), CHECK (
		approval_status IN ('pending', 'approved', 'denied', 'timeout', 'canceled')
	), CHECK (
		execution_status IS NULL OR execution_status IN ('dispatching', 'completed', 'failed', 'uncertain')
	), CHECK (result_json IS NULL OR json_valid(result_json)), CHECK (error_json IS NULL OR json_valid(error_json)), CHECK (expires_at > requested_at), CHECK (resume_fence IN (0, 1)), CHECK (origin IN ('palette', 'component', 'hosted_tool', 'provider_request')), CHECK (original_args_json IS NULL OR json_valid(original_args_json)), CHECK (json_valid(editable_json) AND json_type(editable_json) = 'array'), CHECK (grant_state IN ('waiting', 'ready', 'used', 'expired')), CHECK (wake_state IN ('none', 'due', 'queued', 'done')), CHECK (
		(origin IN ('palette', 'component') AND session_id IS NULL AND instance_id IS NULL)
		OR (origin IN ('hosted_tool', 'provider_request')
			AND trim(coalesce(session_id, '')) <> '' AND trim(coalesce(instance_id, '')) <> '')
	), CHECK ((origin = 'provider_request') = (target_kind = 'provider_action')), CHECK (origin <> 'provider_request' OR execution_status IS NULL), CHECK ((target_kind = 'tool' AND trim(coalesce(tool_id, '')) <> '') OR target_kind <> 'tool'), CHECK ((approval_status = 'pending' AND resolved_at IS NULL) OR (approval_status <> 'pending' AND resolved_at IS NOT NULL)), CHECK ((execution_status IS NULL AND executed_at IS NULL) OR execution_status IS NOT NULL));
-- copy rows from old table "tool_approval_pending" to new temporary table "new_tool_approval_pending"
INSERT INTO `new_tool_approval_pending` (`approval_id`, `profile_id`, `workspace_id`, `invocation_id`, `target_kind`, `tool_id`, `target_json`, `command_id`, `args_json`, `approval_status`, `execution_status`, `result_json`, `error_json`, `requested_at`, `expires_at`, `resolved_at`, `executed_at`, `resume_fence`) SELECT `approval_id`, `profile_id`, `workspace_id`, `invocation_id`, `target_kind`, `tool_id`, `target_json`, `command_id`, `args_json`, `approval_status`, `execution_status`, `result_json`, `error_json`, `requested_at`, `expires_at`, `resolved_at`, `executed_at`, `resume_fence` FROM `tool_approval_pending`;
-- drop "tool_approval_pending" table after copying rows
DROP TABLE `tool_approval_pending`;
-- rename temporary table "new_tool_approval_pending" to "tool_approval_pending"
ALTER TABLE `new_tool_approval_pending` RENAME TO `tool_approval_pending`;
-- create index "tool_approval_pending_invocation_id" to table: "tool_approval_pending"
CREATE UNIQUE INDEX `tool_approval_pending_invocation_id` ON `tool_approval_pending` (`invocation_id`);
-- create index "idx_tool_approval_pending_workspace_status" to table: "tool_approval_pending"
CREATE INDEX `idx_tool_approval_pending_workspace_status` ON `tool_approval_pending` (`workspace_id`, `approval_status`, `expires_at`, `approval_id`);
-- create index "idx_tool_approval_pending_recovery" to table: "tool_approval_pending"
CREATE INDEX `idx_tool_approval_pending_recovery` ON `tool_approval_pending` (`approval_status`, `execution_status`, `resume_fence`, `expires_at`);
-- create index "idx_tool_approval_pending_request" to table: "tool_approval_pending"
CREATE UNIQUE INDEX `idx_tool_approval_pending_request` ON `tool_approval_pending` (`session_id`, `origin`, `executor_key`, `request_digest`) WHERE approval_status = 'pending' AND origin IN ('hosted_tool', 'provider_request');
-- create "new_agent_instances" table
CREATE TABLE `new_agent_instances` (`id` text NULL, `profile_id` text NOT NULL, `agent_name` text NOT NULL, `workspace_id` text NOT NULL DEFAULT '', `state` text NOT NULL, `pause_reason` text NOT NULL DEFAULT '', `main_session_id` text NULL, `grant_ceiling` text NOT NULL DEFAULT '', `permission_ceiling` text NOT NULL DEFAULT '{}', `checks_enabled` integer NOT NULL DEFAULT 1, `depth` integer NOT NULL DEFAULT 0, `created_by_kind` text NOT NULL, `created_by_id` text NOT NULL, `created_at` text NOT NULL, `updated_at` text NOT NULL, `archived_at` text NULL, `skill_auto_approve` integer NOT NULL DEFAULT 0, `creator_limits` text NOT NULL DEFAULT '', `monthly_limit_tokens` integer NULL, `monthly_limit_usd` text NULL, `follow_ups_enabled` integer NOT NULL DEFAULT 1, `auto_memory_enabled` integer NOT NULL DEFAULT 1, PRIMARY KEY (`id`), CONSTRAINT `0` FOREIGN KEY (`main_session_id`) REFERENCES `sessions` (`id`) ON UPDATE NO ACTION ON DELETE SET NULL, CONSTRAINT `1` FOREIGN KEY (`profile_id`) REFERENCES `profiles` (`id`) ON UPDATE NO ACTION ON DELETE NO ACTION, CHECK (state IN ('starting', 'active', 'paused')), CHECK (grant_ceiling IN ('', 'unrestricted')), CHECK (json_valid(permission_ceiling)), CHECK (checks_enabled IN (0, 1)), CHECK (depth IN (0, 1)), CHECK (skill_auto_approve IN (0, 1)), CHECK (monthly_limit_tokens IS NULL OR monthly_limit_tokens >= 0), CHECK (monthly_limit_usd IS NULL OR length(trim(monthly_limit_usd)) > 0), CHECK (follow_ups_enabled IN (0, 1)), CHECK (auto_memory_enabled IN (0, 1)));
-- copy rows from old table "agent_instances" to new temporary table "new_agent_instances"
INSERT INTO `new_agent_instances` (`id`, `profile_id`, `agent_name`, `workspace_id`, `state`, `pause_reason`, `main_session_id`, `grant_ceiling`, `permission_ceiling`, `checks_enabled`, `depth`, `created_by_kind`, `created_by_id`, `created_at`, `updated_at`, `archived_at`, `skill_auto_approve`, `creator_limits`) SELECT `id`, `profile_id`, `agent_name`, `workspace_id`, `state`, `pause_reason`, `main_session_id`, `grant_ceiling`, `permission_ceiling`, `checks_enabled`, `depth`, `created_by_kind`, `created_by_id`, `created_at`, `updated_at`, `archived_at`, `skill_auto_approve`, `creator_limits` FROM `agent_instances`;
-- drop "agent_instances" table after copying rows
DROP TABLE `agent_instances`;
-- rename temporary table "new_agent_instances" to "agent_instances"
ALTER TABLE `new_agent_instances` RENAME TO `agent_instances`;
-- create index "idx_agent_instances_live_identity" to table: "agent_instances"
CREATE UNIQUE INDEX `idx_agent_instances_live_identity` ON `agent_instances` (`profile_id`, `agent_name`, `workspace_id`) WHERE archived_at IS NULL;
-- create index "idx_agent_instances_main_session" to table: "agent_instances"
CREATE INDEX `idx_agent_instances_main_session` ON `agent_instances` (`main_session_id`);
-- create index "idx_agent_instances_workspace" to table: "agent_instances"
CREATE INDEX `idx_agent_instances_workspace` ON `agent_instances` (`workspace_id`);
-- create index "idx_agent_instances_activity" to table: "agent_instances"
CREATE INDEX `idx_agent_instances_activity` ON `agent_instances` (`profile_id`, `agent_name`, `workspace_id`);
-- create "new_agent_instance_reports" table
CREATE TABLE `new_agent_instance_reports` (`id` text NULL, `instance_id` text NOT NULL, `source_key` text NOT NULL, `kind` text NOT NULL, `payload` text NOT NULL, `fingerprint` text NOT NULL DEFAULT '', `state` text NOT NULL DEFAULT 'pending', `prompt_admission_id` text NOT NULL DEFAULT '', `event_session_id` text NOT NULL DEFAULT '', `event_seq` integer NOT NULL DEFAULT 0, `created_at` text NOT NULL, `delivered_at` text NULL, `recovery_noted` integer NOT NULL DEFAULT 0, `picks_tracked` integer NOT NULL DEFAULT 0, PRIMARY KEY (`id`), CONSTRAINT `0` FOREIGN KEY (`instance_id`) REFERENCES `agent_instances` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (kind IN ('proposal', 'failure', 'approval_expired', 'interrupted', 'rotation_failed', 'rotation_deferred', 'activity', 'delivery_unchecked', 'repeat_stopped')), CHECK (json_valid(payload)), CHECK (state IN ('pending', 'reserved', 'delivered', 'indeterminate')), CHECK (recovery_noted IN (0, 1)), CHECK (picks_tracked IN (0, 1)));
-- copy rows from old table "agent_instance_reports" to new temporary table "new_agent_instance_reports"
INSERT INTO `new_agent_instance_reports` (`id`, `instance_id`, `source_key`, `kind`, `payload`, `fingerprint`, `state`, `prompt_admission_id`, `event_session_id`, `event_seq`, `created_at`, `delivered_at`, `recovery_noted`, `picks_tracked`) SELECT `id`, `instance_id`, `source_key`, `kind`, `payload`, `fingerprint`, `state`, `prompt_admission_id`, `event_session_id`, `event_seq`, `created_at`, `delivered_at`, `recovery_noted`, `picks_tracked` FROM `agent_instance_reports`;
-- drop "agent_instance_reports" table after copying rows
DROP TABLE `agent_instance_reports`;
-- rename temporary table "new_agent_instance_reports" to "agent_instance_reports"
ALTER TABLE `new_agent_instance_reports` RENAME TO `agent_instance_reports`;
-- create index "agent_instance_reports_source_key" to table: "agent_instance_reports"
CREATE UNIQUE INDEX `agent_instance_reports_source_key` ON `agent_instance_reports` (`source_key`);
-- create index "idx_agent_instance_reports_history" to table: "agent_instance_reports"
CREATE INDEX `idx_agent_instance_reports_history` ON `agent_instance_reports` (`instance_id`, `created_at`, `id`);
-- create index "idx_agent_instance_reports_pending" to table: "agent_instance_reports"
CREATE INDEX `idx_agent_instance_reports_pending` ON `agent_instance_reports` (`instance_id`, `state`, `created_at`, `id`);
-- create index "idx_agent_instance_reports_unnoted" to table: "agent_instance_reports"
CREATE INDEX `idx_agent_instance_reports_unnoted` ON `agent_instance_reports` (`id`) WHERE state = 'indeterminate' AND recovery_noted = 0;
-- create "new_automation_jobs" table
CREATE TABLE `new_automation_jobs` (`id` text NULL, `profile_id` text NOT NULL, `scope` text NOT NULL, `name` text NOT NULL, `agent_name` text NOT NULL, `workspace_id` text NULL, `prompt` text NOT NULL, `schedule` text NULL, `task` text NULL, `enabled` boolean NOT NULL DEFAULT 1, `retry` text NOT NULL, `fire_limit` text NOT NULL, `source` text NOT NULL DEFAULT 'dynamic', `target_kind` text NOT NULL DEFAULT 'agent', `loop_workspace_id` text NULL, `loop_name` text NULL, `loop_inputs` text NULL, `loop_input_mapping` text NULL, `loop_input_command` text NULL, `created_at` text NOT NULL, `updated_at` text NOT NULL, `grant_ceiling` text NOT NULL DEFAULT '', `target_instance_scope` text NOT NULL DEFAULT '', `expires_at` text NULL, `delivery_mode` text NOT NULL DEFAULT 'check', `respect_quiet_window` integer NOT NULL DEFAULT 1, `required_reads` text NOT NULL DEFAULT '[]', `failure_limit` integer NOT NULL DEFAULT 0, `authored_by` text NOT NULL DEFAULT '', `author_level` text NOT NULL DEFAULT '', `author_words_json` text NOT NULL DEFAULT '', `author_instance_id` text NOT NULL DEFAULT '', PRIMARY KEY (`id`), CONSTRAINT `0` FOREIGN KEY (`loop_workspace_id`) REFERENCES `workspaces` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT `1` FOREIGN KEY (`workspace_id`) REFERENCES `workspaces` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT `2` FOREIGN KEY (`profile_id`) REFERENCES `profiles` (`id`) ON UPDATE NO ACTION ON DELETE NO ACTION, CHECK (scope IN ('global', 'workspace')), CHECK (target_kind IN ('agent', 'loop', 'agent_instance')), CHECK (delivery_mode IN ('check', 'report_always', 'act')), CHECK (respect_quiet_window IN (0, 1)), CHECK (json_valid(required_reads) AND json_type(required_reads) = 'array'), CHECK (failure_limit >= 0), CHECK (authored_by IN ('', 'operator', 'agent', 'config', 'package')), CHECK (author_level IN ('', 'deny-all', 'approve-reads', 'approve-edits', 'auto', 'approve-all')), CHECK (author_words_json = '' OR json_valid(author_words_json)), CHECK (delivery_mode <> 'act' OR (
			authored_by <> '' AND author_words_json <> '' AND (authored_by <> 'agent' OR author_level <> '')
		)), CHECK (
			(scope = 'global' AND workspace_id IS NULL) OR
			(scope = 'workspace' AND workspace_id IS NOT NULL)
		));
-- copy rows from old table "automation_jobs" to new temporary table "new_automation_jobs"
INSERT INTO `new_automation_jobs` (`id`, `profile_id`, `scope`, `name`, `agent_name`, `workspace_id`, `prompt`, `schedule`, `task`, `enabled`, `retry`, `fire_limit`, `source`, `target_kind`, `loop_workspace_id`, `loop_name`, `loop_inputs`, `loop_input_mapping`, `loop_input_command`, `created_at`, `updated_at`, `grant_ceiling`, `target_instance_scope`, `expires_at`, `delivery_mode`, `respect_quiet_window`, `required_reads`, `failure_limit`) SELECT `id`, `profile_id`, `scope`, `name`, `agent_name`, `workspace_id`, `prompt`, `schedule`, `task`, `enabled`, `retry`, `fire_limit`, `source`, `target_kind`, `loop_workspace_id`, `loop_name`, `loop_inputs`, `loop_input_mapping`, `loop_input_command`, `created_at`, `updated_at`, `grant_ceiling`, `target_instance_scope`, `expires_at`, `delivery_mode`, `respect_quiet_window`, `required_reads`, `failure_limit` FROM `automation_jobs`;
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
-- create "action_decisions" table
CREATE TABLE `action_decisions` (`id` text NOT NULL, `session_id` text NOT NULL, `instance_id` text NOT NULL, `tool_id` text NOT NULL, `input_digest` text NOT NULL, `verdict` text NOT NULL, `decided_by` text NOT NULL, `risk` text NOT NULL DEFAULT '', `reason` text NOT NULL, `model` text NOT NULL DEFAULT '', `summary` text NOT NULL, `created_at` integer NOT NULL, PRIMARY KEY (`id`), CONSTRAINT `0` FOREIGN KEY (`instance_id`) REFERENCES `agent_instances` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (verdict IN ('run', 'review', 'ask', 'refuse')), CHECK (decided_by IN ('policy', 'reviewer', 'person')), CHECK (risk IN ('', 'low', 'medium', 'high')));
-- create index "idx_action_decisions_history" to table: "action_decisions"
CREATE INDEX `idx_action_decisions_history` ON `action_decisions` (`instance_id`, `created_at`, `id`);
-- create index "idx_action_decisions_session" to table: "action_decisions"
CREATE INDEX `idx_action_decisions_session` ON `action_decisions` (`session_id`, `created_at`, `id`);
-- create "request_reminders" table
CREATE TABLE `request_reminders` (`profile_id` text NOT NULL, `request_kind` text NOT NULL, `session_id` text NOT NULL DEFAULT '', `workspace_id` text NOT NULL DEFAULT '', `ended_at` integer NULL, `request_id` text NOT NULL, `step` integer NOT NULL, `due_at` integer NOT NULL, `event_id` text NOT NULL DEFAULT '', `delivery_request_id` text NOT NULL DEFAULT '', `claimed_at` integer NULL, `silent` integer NOT NULL DEFAULT 0, `state` text NOT NULL DEFAULT 'waiting', PRIMARY KEY (`request_kind`, `request_id`, `step`), CONSTRAINT `0` FOREIGN KEY (`profile_id`) REFERENCES `profiles` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (step IN (0, 1, 2)), CHECK (silent IN (0, 1)), CHECK (state IN ('waiting', 'sending', 'sent', 'canceled')));
-- create index "idx_request_reminders_due" to table: "request_reminders"
CREATE INDEX `idx_request_reminders_due` ON `request_reminders` (`state`, `due_at`);
-- create index "idx_request_reminders_profile" to table: "request_reminders"
CREATE INDEX `idx_request_reminders_profile` ON `request_reminders` (`profile_id`);
-- create index "idx_request_reminders_session" to table: "request_reminders"
CREATE INDEX `idx_request_reminders_session` ON `request_reminders` (`session_id`) WHERE ended_at IS NULL;
-- create index "idx_request_reminders_end" to table: "request_reminders"
CREATE INDEX `idx_request_reminders_end` ON `request_reminders` (`ended_at`) WHERE ended_at IS NOT NULL;
-- create index "idx_request_reminders_event" to table: "request_reminders"
CREATE INDEX `idx_request_reminders_event` ON `request_reminders` (`event_id`) WHERE state='sending';
-- create index "idx_request_reminders_group" to table: "request_reminders"
CREATE INDEX `idx_request_reminders_group` ON `request_reminders` (`event_id`) WHERE delivery_request_id<>'';
-- create "agent_follow_ups" table
CREATE TABLE `agent_follow_ups` (`id` text NOT NULL, `instance_id` text NOT NULL, `origin` text NOT NULL, `kind` text NOT NULL, `owner` text NOT NULL, `title` text NOT NULL, `quote` text NULL, `quote_digest` text NULL, `due_at` integer NULL, `due_date_only` integer NOT NULL DEFAULT 0, `timezone` text NOT NULL DEFAULT '', `person` text NOT NULL DEFAULT '', `subject` text NOT NULL DEFAULT '', `source_tool` text NOT NULL DEFAULT '', `source_account` text NOT NULL DEFAULT '', `source_ref` text NOT NULL DEFAULT '', `source_session_id` text NULL, `source_turn_id` text NULL, `evidence_after` integer NULL, `source_anchor` text NOT NULL DEFAULT '', `state` text NOT NULL DEFAULT 'open', `snoozed_until` integer NULL, `deadline_generation` integer NOT NULL DEFAULT 1, `nudged_generation` integer NOT NULL DEFAULT 0, `last_check_at` integer NULL, `last_check_error` text NOT NULL DEFAULT '', `closed_reason` text NOT NULL DEFAULT '', `closed_at` integer NULL, PRIMARY KEY (`id`), CONSTRAINT `0` FOREIGN KEY (`instance_id`) REFERENCES `agent_instances` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (origin IN ('conversation', 'manual')), CHECK (kind IN ('commitment', 'reply')), CHECK (owner IN ('agent', 'person', 'third_party')), CHECK (due_date_only IN (0, 1)), CHECK (state IN ('open', 'snoozed', 'done', 'dismissed')), CHECK ((origin = 'manual' AND quote IS NULL AND quote_digest IS NULL)
        OR (origin = 'conversation' AND quote IS NOT NULL AND quote <> ''
            AND quote_digest IS NOT NULL AND quote_digest <> ''
            AND source_session_id IS NOT NULL AND source_session_id <> ''
            AND source_turn_id IS NOT NULL AND source_turn_id <> '')));
-- create index "idx_agent_follow_ups_source" to table: "agent_follow_ups"
CREATE UNIQUE INDEX `idx_agent_follow_ups_source` ON `agent_follow_ups` (`source_session_id`, `source_turn_id`, `quote_digest`) WHERE origin = 'conversation';
-- create index "idx_agent_follow_ups_due" to table: "agent_follow_ups"
CREATE INDEX `idx_agent_follow_ups_due` ON `agent_follow_ups` (`instance_id`, `state`, `due_at`);
-- create "agent_proposal_outcomes" table
CREATE TABLE `agent_proposal_outcomes` (`report_id` text NOT NULL, `proposal_index` integer NOT NULL, `instance_id` text NOT NULL, `kind` text NOT NULL, `outcome` text NOT NULL, `at` integer NOT NULL, PRIMARY KEY (`report_id`, `proposal_index`, `outcome`, `at`), CONSTRAINT `0` FOREIGN KEY (`instance_id`) REFERENCES `agent_instances` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (proposal_index >= 0), CHECK (outcome IN ('seen', 'picked', 'dismissed', 'snoozed')));
-- create index "idx_agent_proposal_outcomes_history" to table: "agent_proposal_outcomes"
CREATE INDEX `idx_agent_proposal_outcomes_history` ON `agent_proposal_outcomes` (`instance_id`, `kind`, `at`);
-- create "agent_proposal_kinds" table
CREATE TABLE `agent_proposal_kinds` (`instance_id` text NOT NULL, `kind` text NOT NULL, `held_until` integer NULL, `released_at` integer NULL, `updated_at` integer NOT NULL, PRIMARY KEY (`instance_id`, `kind`), CONSTRAINT `0` FOREIGN KEY (`instance_id`) REFERENCES `agent_instances` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE);
-- create "suspicious_content" table
CREATE TABLE `suspicious_content` (`id` text NOT NULL, `instance_id` text NOT NULL, `session_id` text NULL, `turn_id` text NULL, `source` text NOT NULL, `source_ref` text NOT NULL, `rule` text NOT NULL, `content_redacted` text NOT NULL, `content_digest` text NOT NULL, `state` text NOT NULL DEFAULT 'held', `created_at` integer NOT NULL, `cleared_at` integer NULL, PRIMARY KEY (`id`), CONSTRAINT `0` FOREIGN KEY (`instance_id`) REFERENCES `agent_instances` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (length(CAST(content_redacted AS BLOB)) <= 8192), CHECK (state IN ('held', 'released', 'dismissed')));
-- create index "idx_suspicious_content_history" to table: "suspicious_content"
CREATE INDEX `idx_suspicious_content_history` ON `suspicious_content` (`instance_id`, `state`, `created_at`);
-- create index "idx_suspicious_content_session" to table: "suspicious_content"
CREATE INDEX `idx_suspicious_content_session` ON `suspicious_content` (`session_id`) WHERE cleared_at IS NULL;
-- create "external_operations" table
CREATE TABLE `external_operations` (`id` text NOT NULL, `session_id` text NOT NULL, `instance_id` text NOT NULL, `tool_id` text NOT NULL, `account` text NOT NULL DEFAULT '', `effect_digest` text NOT NULL, `request_key` text NOT NULL, `approval_id` text NULL, `state` text NOT NULL, `receipt_json` text NULL, `created_at` integer NOT NULL, `sent_at` integer NULL, `finished_at` integer NULL, PRIMARY KEY (`id`), CONSTRAINT `0` FOREIGN KEY (`instance_id`) REFERENCES `agent_instances` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (state IN ('prepared', 'sent', 'confirmed', 'failed', 'uncertain', 'resolved')), CHECK (receipt_json IS NULL OR json_valid(receipt_json)));
-- create index "external_operations_request_key" to table: "external_operations"
CREATE UNIQUE INDEX `external_operations_request_key` ON `external_operations` (`request_key`);
-- create index "idx_external_operations_active_effect" to table: "external_operations"
CREATE UNIQUE INDEX `idx_external_operations_active_effect` ON `external_operations` (`effect_digest`) WHERE state IN ('sent', 'uncertain');
-- create index "idx_external_operations_history" to table: "external_operations"
CREATE INDEX `idx_external_operations_history` ON `external_operations` (`instance_id`, `state`, `created_at`);
-- create "turn_checks" table
CREATE TABLE `turn_checks` (`origin_session_id` text NOT NULL, `request_id` text NOT NULL, `state` text NOT NULL, `correction_session_id` text NULL, `correction_message_id` text NOT NULL DEFAULT '', `checked_turn_id` text NOT NULL, `published_at` integer NOT NULL DEFAULT 0, `updated_at` integer NOT NULL, PRIMARY KEY (`origin_session_id`, `request_id`), CONSTRAINT `0` FOREIGN KEY (`correction_session_id`) REFERENCES `sessions` (`id`) ON UPDATE NO ACTION ON DELETE SET NULL, CONSTRAINT `1` FOREIGN KEY (`origin_session_id`) REFERENCES `sessions` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (state IN (
        'checking', 'due', 'queued', 'unchecked', 'blocked', 'waiting', 'done', 'needs_you', 'superseded'
    )));
-- create "monthly_budget_state" table
CREATE TABLE `monthly_budget_state` (`profile_id` text NOT NULL, `scope` text NOT NULL, `month` text NOT NULL, `notified_80_at` integer NULL, `paused_at` integer NULL, `resumed_at` integer NULL, `global_resumed_at` integer NULL, PRIMARY KEY (`profile_id`, `scope`, `month`), CONSTRAINT `0` FOREIGN KEY (`profile_id`) REFERENCES `profiles` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE);
-- create "agent_always_ask" table
CREATE TABLE `agent_always_ask` (`instance_id` text NOT NULL, `subject` text NOT NULL, `created_at` integer NOT NULL, PRIMARY KEY (`instance_id`, `subject`), CONSTRAINT `0` FOREIGN KEY (`instance_id`) REFERENCES `agent_instances` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE);
-- create "agent_memory_origins" table
CREATE TABLE `agent_memory_origins` (`profile_id` text NOT NULL, `origin` text NOT NULL, `agent_name` text NOT NULL, `entry_digest` text NOT NULL, `session_id` text NOT NULL, `turn_id` text NOT NULL, `quote` text NOT NULL, `created_at` integer NOT NULL, `pending_replace` text NULL, PRIMARY KEY (`profile_id`, `origin`, `agent_name`, `entry_digest`), CONSTRAINT `0` FOREIGN KEY (`profile_id`) REFERENCES `profiles` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE);
-- create "agent_memory_removed" table
CREATE TABLE `agent_memory_removed` (`profile_id` text NOT NULL, `origin` text NOT NULL, `agent_name` text NOT NULL, `entry_digest` text NOT NULL, `session_id` text NOT NULL, `turn_id` text NOT NULL, `state` text NOT NULL, `target_digest` text NOT NULL DEFAULT '', `removed_at` integer NOT NULL, PRIMARY KEY (`profile_id`, `origin`, `agent_name`, `entry_digest`, `session_id`, `turn_id`), CONSTRAINT `0` FOREIGN KEY (`profile_id`) REFERENCES `profiles` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (state IN ('intent', 'applied')));
-- create "agent_extraction_turns" table
CREATE TABLE `agent_extraction_turns` (`seq` integer NULL PRIMARY KEY AUTOINCREMENT, `instance_id` text NOT NULL, `extractor` text NOT NULL, `session_id` text NOT NULL, `turn_id` text NOT NULL, `turn_at` integer NOT NULL, `profile_id` text NOT NULL, `origin` text NOT NULL, `agent_name` text NOT NULL, `attempts` integer NOT NULL DEFAULT 0, `transient_failures` integer NOT NULL DEFAULT 0, `next_attempt_at` integer NOT NULL DEFAULT 0, `state` text NOT NULL DEFAULT 'pending', CONSTRAINT `0` FOREIGN KEY (`instance_id`) REFERENCES `agent_instances` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (extractor IN ('memory', 'follow_up')), CHECK (attempts >= 0), CHECK (transient_failures >= 0), CHECK (state IN ('pending', 'complete', 'failed')));
-- create index "agent_extraction_turns_instance_id_extractor_session_id_turn_id" to table: "agent_extraction_turns"
CREATE UNIQUE INDEX `agent_extraction_turns_instance_id_extractor_session_id_turn_id` ON `agent_extraction_turns` (`instance_id`, `extractor`, `session_id`, `turn_id`);
-- create index "idx_agent_extraction_pending" to table: "agent_extraction_turns"
CREATE INDEX `idx_agent_extraction_pending` ON `agent_extraction_turns` (`instance_id`, `extractor`, `seq`) WHERE state = 'pending';
-- create "agent_extraction_cursors" table
CREATE TABLE `agent_extraction_cursors` (`instance_id` text NOT NULL, `extractor` text NOT NULL, `last_seq` integer NOT NULL, `session_id` text NOT NULL, `turn_id` text NOT NULL, PRIMARY KEY (`instance_id`, `extractor`), CONSTRAINT `0` FOREIGN KEY (`instance_id`) REFERENCES `agent_instances` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (extractor IN ('memory', 'follow_up')));
-- create "session_content_marks" table
CREATE TABLE `session_content_marks` (`session_id` text NOT NULL, `rule` text NOT NULL, PRIMARY KEY (`session_id`), CONSTRAINT `0` FOREIGN KEY (`session_id`) REFERENCES `sessions` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE);
-- create "session_result_urls" table
CREATE TABLE `session_result_urls` (`session_id` text NOT NULL, `digest` text NOT NULL, PRIMARY KEY (`session_id`, `digest`), CONSTRAINT `0` FOREIGN KEY (`session_id`) REFERENCES `sessions` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (length(digest) = 64));
-- Keep the existing component dispatcher and its original invocation.
UPDATE tool_approval_pending SET origin = 'component'
WHERE target_kind = 'tool' AND command_id = 'transcript-component';

-- Credential times are Unix seconds. Keep each delivered or withdrawn notice closed.
INSERT INTO request_reminders (profile_id, session_id, workspace_id, request_kind, request_id, step, due_at, state)
SELECT profile_id, coalesce(session_id, ''), coalesce(workspace_id, ''), 'credential', request_id, step, created_at + delay,
    CASE
        WHEN push_acknowledged = 1 OR reminder_state = 'dropped' THEN 'canceled'
        WHEN step = 0 AND (reminder_state = 'sent' OR created_at < unixepoch() - 600) THEN 'sent'
        WHEN step = 1 AND reminder_state = 'sent' THEN 'sent'
        ELSE 'waiting'
    END
FROM credential_requests CROSS JOIN (SELECT 0 AS step, 0 AS delay UNION ALL SELECT 1, 900 UNION ALL SELECT 2, 14400)
WHERE status = 'pending';
-- The previous source did not send a first notice for nonblocking questions.
INSERT INTO request_reminders (profile_id, session_id, workspace_id, request_kind, request_id, step, due_at)
SELECT s.profile_id, s.id, s.workspace_id, 'question', i.interaction_id, step, unixepoch(i.created_at) + delay
FROM session_pending_interactions i JOIN sessions s ON s.id = i.session_id
CROSS JOIN (SELECT 0 AS step, 0 AS delay UNION ALL SELECT 1, 900 UNION ALL SELECT 2, 14400)
WHERE i.kind = 'clarify' AND i.status IN ('pending', 'orphaned')
  AND json_extract(i.payload_json, '$.mode') = 'nonblocking'
  AND s.archived_at IS NULL AND s.parked_at IS NULL;
-- enable back the enforcement of foreign-keys constraints
PRAGMA foreign_keys = on;
-- apply declarative trigger "agent_instances_workspace_insert_guard" on table "agent_instances"
-- +goose StatementBegin
CREATE TRIGGER agent_instances_workspace_insert_guard
BEFORE INSERT ON agent_instances
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN
    SELECT RAISE(ABORT, 'workspace not found');
END;
-- +goose StatementEnd
-- apply declarative trigger "agent_instances_workspace_update_guard" on table "agent_instances"
-- +goose StatementBegin
CREATE TRIGGER agent_instances_workspace_update_guard
BEFORE UPDATE OF workspace_id ON agent_instances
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
-- apply declarative trigger "automation_suggestions_profile_owner_active" on table "automation_suggestions"
-- +goose StatementBegin
CREATE TRIGGER automation_suggestions_profile_owner_active BEFORE INSERT ON automation_suggestions BEGIN
	SELECT CASE WHEN NOT EXISTS (SELECT 1 FROM profiles WHERE id = NEW.profile_id AND state = 'active') THEN RAISE(ABORT, 'profile_archived') END;
	SELECT CASE WHEN EXISTS (SELECT 1 FROM profile_lifecycle_ops WHERE profile_id = NEW.profile_id AND status <> 'done') THEN RAISE(ABORT, 'profile_unavailable') END;
END;
-- +goose StatementEnd
-- apply declarative trigger "automation_suggestions_profile_owner_immutable" on table "automation_suggestions"
-- +goose StatementBegin
CREATE TRIGGER automation_suggestions_profile_owner_immutable BEFORE UPDATE OF profile_id ON automation_suggestions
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
-- apply declarative trigger "tool_approval_pending_profile_owner_active" on table "tool_approval_pending"
-- +goose StatementBegin
CREATE TRIGGER tool_approval_pending_profile_owner_active BEFORE INSERT ON tool_approval_pending BEGIN
	SELECT CASE WHEN NOT EXISTS (SELECT 1 FROM profiles WHERE id = NEW.profile_id AND state = 'active') THEN RAISE(ABORT, 'profile_archived') END;
	SELECT CASE WHEN EXISTS (SELECT 1 FROM profile_lifecycle_ops WHERE profile_id = NEW.profile_id AND status <> 'done') THEN RAISE(ABORT, 'profile_unavailable') END;
END;
-- +goose StatementEnd
-- apply declarative trigger "tool_approval_pending_profile_owner_immutable" on table "tool_approval_pending"
-- +goose StatementBegin
CREATE TRIGGER tool_approval_pending_profile_owner_immutable BEFORE UPDATE OF profile_id ON tool_approval_pending
WHEN NEW.profile_id <> OLD.profile_id BEGIN SELECT RAISE(ABORT, 'profile_owner_immutable'); END;
-- +goose StatementEnd
-- apply declarative trigger "tool_approval_pending_workspace_insert_guard" on table "tool_approval_pending"
-- +goose StatementBegin
CREATE TRIGGER tool_approval_pending_workspace_insert_guard
BEFORE INSERT ON tool_approval_pending
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN SELECT RAISE(ABORT, 'workspace not found'); END;
-- +goose StatementEnd
-- apply declarative trigger "tool_approval_pending_workspace_update_guard" on table "tool_approval_pending"
-- +goose StatementBegin
CREATE TRIGGER tool_approval_pending_workspace_update_guard
BEFORE UPDATE OF workspace_id ON tool_approval_pending
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN SELECT RAISE(ABORT, 'workspace not found'); END;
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
-- apply declarative trigger "reminder_approval_close" on table "tool_approval_pending"
-- +goose StatementBegin
CREATE TRIGGER reminder_approval_close AFTER UPDATE OF approval_status ON tool_approval_pending
WHEN OLD.approval_status='pending' AND NEW.approval_status<>'pending'
BEGIN
  UPDATE request_reminders SET state='canceled',ended_at=NEW.resolved_at/1000
  WHERE request_kind='approval' AND request_id=NEW.approval_id;
END;
-- +goose StatementEnd
-- apply declarative trigger "reminder_approval_delete" on table "tool_approval_pending"
-- +goose StatementBegin
CREATE TRIGGER reminder_approval_delete AFTER DELETE ON tool_approval_pending
BEGIN
  UPDATE request_reminders SET state='canceled',ended_at=unixepoch()
  WHERE request_kind='approval' AND request_id=OLD.approval_id AND ended_at IS NULL;
END;
-- +goose StatementEnd
-- apply declarative trigger "reminder_approval_open" on table "tool_approval_pending"
-- +goose StatementBegin
CREATE TRIGGER reminder_approval_open AFTER INSERT ON tool_approval_pending
WHEN NEW.origin IN ('hosted_tool','provider_request') AND NEW.approval_status='pending'
BEGIN
  INSERT INTO request_reminders(profile_id,session_id,workspace_id,request_kind,request_id,step,due_at)
  SELECT NEW.profile_id,NEW.session_id,COALESCE(NEW.workspace_id,''),'approval',NEW.approval_id,step,NEW.requested_at/1000+delay
  FROM (SELECT 0 AS step,0 AS delay UNION ALL SELECT 1,900 UNION ALL SELECT 2,14400);
END;
-- +goose StatementEnd
-- apply declarative trigger "reminder_credential_close" on table "credential_requests"
-- +goose StatementBegin
CREATE TRIGGER reminder_credential_close AFTER UPDATE OF status,push_acknowledged ON credential_requests
WHEN OLD.status='pending' AND (NEW.status<>'pending' OR NEW.push_acknowledged=1)
BEGIN
  UPDATE request_reminders SET state='canceled',
    ended_at=CASE WHEN NEW.status<>'pending' THEN COALESCE(NEW.decided_at,unixepoch()) END
  WHERE request_kind='credential' AND request_id=NEW.request_id;
END;
-- +goose StatementEnd
-- apply declarative trigger "reminder_credential_delete" on table "credential_requests"
-- +goose StatementBegin
CREATE TRIGGER reminder_credential_delete AFTER DELETE ON credential_requests
BEGIN
  UPDATE request_reminders SET state='canceled',ended_at=unixepoch()
  WHERE request_kind='credential' AND request_id=OLD.request_id AND ended_at IS NULL;
END;
-- +goose StatementEnd
-- apply declarative trigger "reminder_credential_open" on table "credential_requests"
-- +goose StatementBegin
CREATE TRIGGER reminder_credential_open AFTER INSERT ON credential_requests
WHEN NEW.status='pending' AND NEW.push_acknowledged=0
BEGIN
  INSERT INTO request_reminders(profile_id,session_id,workspace_id,request_kind,request_id,step,due_at)
  SELECT NEW.profile_id,NEW.session_id,NEW.workspace_id,'credential',NEW.request_id,step,NEW.created_at+delay
  FROM (SELECT 0 AS step,0 AS delay UNION ALL SELECT 1,900 UNION ALL SELECT 2,14400);
END;
-- +goose StatementEnd
-- apply declarative trigger "reminder_question_close" on table "session_pending_interactions"
-- +goose StatementBegin
CREATE TRIGGER reminder_question_close AFTER UPDATE OF status ON session_pending_interactions
WHEN OLD.status IN ('pending','orphaned') AND NEW.status NOT IN ('pending','orphaned')
BEGIN
  UPDATE request_reminders SET state='canceled',ended_at=COALESCE(unixepoch(NEW.resolved_at),unixepoch())
  WHERE request_kind='question' AND request_id=NEW.interaction_id;
END;
-- +goose StatementEnd
-- apply declarative trigger "reminder_question_delete" on table "session_pending_interactions"
-- +goose StatementBegin
CREATE TRIGGER reminder_question_delete AFTER DELETE ON session_pending_interactions
BEGIN
  UPDATE request_reminders SET state='canceled',ended_at=unixepoch()
  WHERE request_kind='question' AND request_id=OLD.interaction_id AND ended_at IS NULL;
END;
-- +goose StatementEnd
-- apply declarative trigger "reminder_question_open" on table "session_pending_interactions"
-- +goose StatementBegin
CREATE TRIGGER reminder_question_open AFTER INSERT ON session_pending_interactions
WHEN NEW.kind='clarify' AND NEW.status IN ('pending','orphaned')
 AND json_extract(NEW.payload_json,'$.mode')='nonblocking'
BEGIN
  INSERT INTO request_reminders(profile_id,session_id,workspace_id,request_kind,request_id,step,due_at)
  SELECT s.profile_id,s.id,s.workspace_id,'question',NEW.interaction_id,step,unixepoch(NEW.created_at)+delay
  FROM sessions s CROSS JOIN (SELECT 0 AS step,0 AS delay UNION ALL SELECT 1,900 UNION ALL SELECT 2,14400)
  WHERE s.id=NEW.session_id;
END;
-- +goose StatementEnd
-- apply declarative trigger "reminder_session_delete" on table "sessions"
-- +goose StatementBegin
CREATE TRIGGER reminder_session_delete BEFORE DELETE ON sessions
BEGIN
  UPDATE request_reminders SET state='canceled',ended_at=unixepoch()
  WHERE session_id=OLD.id AND ended_at IS NULL;
END;
-- +goose StatementEnd
-- apply declarative trigger "reminder_session_later" on table "sessions"
-- +goose StatementBegin
CREATE TRIGGER reminder_session_later AFTER UPDATE OF parked_at,archived_at,profile_id,blocker_ack_revision ON sessions
WHEN (OLD.parked_at IS NULL AND NEW.parked_at IS NOT NULL)
 OR (OLD.archived_at IS NULL AND NEW.archived_at IS NOT NULL)
 OR NEW.profile_id<>OLD.profile_id OR NEW.blocker_ack_revision>OLD.blocker_ack_revision
BEGIN
  UPDATE request_reminders SET state='canceled'
  WHERE session_id=OLD.id AND ended_at IS NULL;
END;
-- +goose StatementEnd
-- apply declarative trigger "reminder_transfer_group" on table "request_reminders"
-- +goose StatementBegin
CREATE TRIGGER reminder_transfer_group AFTER UPDATE OF state ON request_reminders
WHEN OLD.state IN ('sending','sent') AND NEW.state='canceled' AND NEW.event_id<>''
 AND OLD.delivery_request_id=OLD.request_id AND OLD.step>0
BEGIN
  UPDATE request_reminders SET state='waiting',event_id='',delivery_request_id='',silent=1,claimed_at=NULL
  WHERE event_id=OLD.event_id AND delivery_request_id<>'' AND profile_id=OLD.profile_id
    AND state IN ('sending','sent')
    AND NOT EXISTS (
      SELECT 1 FROM request_reminders later
      WHERE later.request_kind=request_reminders.request_kind
        AND later.request_id=request_reminders.request_id
        AND later.step>request_reminders.step AND later.state IN ('sending','sent')
    );
END;
-- +goose StatementEnd
-- apply declarative trigger "reminder_withdraw" on table "request_reminders"
-- +goose StatementBegin
CREATE TRIGGER reminder_withdraw AFTER UPDATE OF state ON request_reminders
WHEN NEW.request_kind IN ('approval','question')
 AND OLD.state IN ('sending','sent') AND NEW.state='canceled' AND NEW.event_id<>''
BEGIN
  INSERT INTO request_reminders(profile_id,session_id,workspace_id,request_kind,request_id,step,due_at,ended_at)
  SELECT NEW.profile_id,NEW.session_id,NEW.workspace_id,NEW.request_kind||'_resolved',NEW.request_id,
    0,COALESCE(NEW.ended_at,unixepoch()),COALESCE(NEW.ended_at,unixepoch())
  WHERE EXISTS (SELECT 1 FROM profiles WHERE id=NEW.profile_id)
  ON CONFLICT(request_kind,request_id,step) DO NOTHING;
END;
-- +goose StatementEnd
