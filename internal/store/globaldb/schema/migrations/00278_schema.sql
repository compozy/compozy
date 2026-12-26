-- +goose Up
-- disable the enforcement of foreign-keys constraints
PRAGMA foreign_keys = off;
-- create "new_sessions" table
CREATE TABLE `new_sessions` (`id` text NULL, `profile_id` text NOT NULL, `name` text NULL, `agent_name` text NOT NULL, `provider` text NOT NULL DEFAULT '', `model` text NOT NULL DEFAULT '', `reasoning_effort` text NOT NULL DEFAULT '', `speed` text NOT NULL DEFAULT '', `acp_options_json` text NOT NULL DEFAULT '[]', `speed_resolution_json` text NOT NULL DEFAULT '', `runtime_status` text NOT NULL DEFAULT 'unbound', `runtime_transition` text NOT NULL DEFAULT '', `runtime_failure` text NOT NULL DEFAULT '', `runtime_generation` integer NOT NULL DEFAULT 0, `runtime_recovery_json` text NOT NULL DEFAULT '', `selected_provider` text NOT NULL DEFAULT '', `selected_model` text NOT NULL DEFAULT '', `selected_reasoning_effort` text NOT NULL DEFAULT '', `selected_speed` text NOT NULL DEFAULT '', `selected_acp_options_json` text NOT NULL DEFAULT '[]', `runtime_selection_revision` integer NOT NULL DEFAULT 0, `workspace_id` text NOT NULL, `scope` text NOT NULL DEFAULT 'workspace', `worktree_id` text NULL, `session_type` text NOT NULL DEFAULT 'user', `state` text NOT NULL, `archived_at` text NULL, `acp_session_id` text NULL, `stop_reason` text NULL, `stop_escalated` boolean NOT NULL DEFAULT FALSE, `stop_verification_failed` boolean NOT NULL DEFAULT FALSE, `stop_detail` text NULL, `subprocess_pid` integer NOT NULL DEFAULT 0, `subprocess_started_at` text NULL, `last_update_at` text NULL, `stall_state` text NOT NULL DEFAULT '', `stall_reason` text NOT NULL DEFAULT '', `activity_json` text NOT NULL DEFAULT '', `attached_to` text NOT NULL DEFAULT '', `attach_expires_at` text NULL, `transcript_epoch` integer NOT NULL DEFAULT 0, `pending_permission_count` integer NOT NULL DEFAULT 0, `pending_clarify_count` integer NOT NULL DEFAULT 0, `attention_revision` integer NOT NULL DEFAULT 0, `last_settled_revision` integer NOT NULL DEFAULT 0, `last_seen_revision` integer NOT NULL DEFAULT 0, `last_seen_at` text NULL, `attention_changed_at` text NULL, `created_at` text NOT NULL, `updated_at` text NOT NULL, `failure_kind` text NULL, `failure_summary` text NOT NULL DEFAULT '', `crash_bundle_path` text NOT NULL DEFAULT '', `parent_session_id` text NULL, `root_session_id` text NULL, `spawn_depth` integer NOT NULL DEFAULT 0, `spawn_role` text NULL, `ttl_expires_at` text NULL, `auto_stop_on_parent` boolean NOT NULL DEFAULT 0, `notify_creator` boolean NOT NULL DEFAULT 1, `spawn_budget_json` text NOT NULL DEFAULT '{}', `permission_policy_json` text NOT NULL DEFAULT '{}', `soul_snapshot_id` text NULL, `soul_digest` text NOT NULL DEFAULT '', `parent_soul_digest` text NOT NULL DEFAULT '', `input_generation` integer NOT NULL DEFAULT 0, `creation_digest` text NULL, `policy_spec_digest` text NULL, `creation_profile_ref` text NULL, `lineage_kind` text NOT NULL DEFAULT '', `origin_message_id` text NULL, `origin_agent_name` text NOT NULL DEFAULT '', `effective_workspace_access` text NOT NULL DEFAULT '', `branch` text NOT NULL DEFAULT '', `ended_early_turn_id` text NOT NULL DEFAULT '', `parked_at` text NULL, `park_reason` text NOT NULL DEFAULT '', `park_until` text NULL, `later_returned_at` text NULL, `instance_id` text NULL, `initiator_kind` text NOT NULL DEFAULT '', `initiator_id` text NOT NULL DEFAULT '', `failure_seen_at` text NULL, `pinned_at` text NULL, `pin_position` integer NULL, `pending_credential_count` integer NOT NULL DEFAULT 0, `annotation_namespace` text NULL, `annotation_key` text NULL, `annotation_kind` text NULL, `annotation_name` text NULL, `annotation_fold` boolean NOT NULL DEFAULT 0, `annotation_intent` text NULL, `annotation_outcome` text NULL, `annotation_left` integer NOT NULL DEFAULT 0, `stop_actor` text NULL, `stop_seq` integer NOT NULL DEFAULT 0, PRIMARY KEY (`id`), CONSTRAINT `0` FOREIGN KEY (`workspace_id`, `worktree_id`) REFERENCES `worktrees` (`workspace_id`, `id`) ON UPDATE NO ACTION ON DELETE NO ACTION, CONSTRAINT `1` FOREIGN KEY (`soul_snapshot_id`) REFERENCES `agent_soul_snapshots` (`id`) ON UPDATE NO ACTION ON DELETE SET NULL, CONSTRAINT `2` FOREIGN KEY (`profile_id`) REFERENCES `profiles` (`id`) ON UPDATE NO ACTION ON DELETE NO ACTION, CHECK (json_valid(acp_options_json)), CHECK (runtime_generation >= 0), CHECK (runtime_recovery_json = '' OR json_valid(runtime_recovery_json)), CHECK (json_valid(selected_acp_options_json)), CHECK (scope IN ('global', 'workspace')), CHECK (stop_escalated IN (0, 1)), CHECK (stop_verification_failed IN (0, 1)), CHECK (pending_permission_count >= 0), CHECK (pending_clarify_count >= 0), CHECK (attention_revision >= 0), CHECK (last_settled_revision >= 0), CHECK (last_seen_revision >= 0), CHECK (creation_digest IS NULL OR length(trim(creation_digest)) > 0), CHECK (policy_spec_digest IS NULL OR length(trim(policy_spec_digest)) > 0), CHECK (creation_profile_ref IS NULL OR length(trim(creation_profile_ref)) > 0), CHECK (lineage_kind IN ('', 'provenance', 'spawn', 'continue', 'fork', 'recovery', 'side', 'move')), CHECK (pending_credential_count >= 0), CHECK ((scope = 'workspace') = (workspace_id <> '')));
-- copy rows from old table "sessions" to new temporary table "new_sessions"
INSERT INTO `new_sessions` (`id`, `profile_id`, `name`, `agent_name`, `provider`, `model`, `reasoning_effort`, `speed`, `acp_options_json`, `speed_resolution_json`, `runtime_status`, `runtime_transition`, `runtime_failure`, `runtime_generation`, `runtime_recovery_json`, `selected_provider`, `selected_model`, `selected_reasoning_effort`, `selected_speed`, `selected_acp_options_json`, `runtime_selection_revision`, `workspace_id`, `scope`, `worktree_id`, `session_type`, `state`, `archived_at`, `acp_session_id`, `stop_reason`, `stop_escalated`, `stop_verification_failed`, `stop_detail`, `subprocess_pid`, `subprocess_started_at`, `last_update_at`, `stall_state`, `stall_reason`, `activity_json`, `attached_to`, `attach_expires_at`, `transcript_epoch`, `pending_permission_count`, `pending_clarify_count`, `attention_revision`, `last_settled_revision`, `last_seen_revision`, `last_seen_at`, `attention_changed_at`, `created_at`, `updated_at`, `failure_kind`, `failure_summary`, `crash_bundle_path`, `parent_session_id`, `root_session_id`, `spawn_depth`, `spawn_role`, `ttl_expires_at`, `auto_stop_on_parent`, `notify_creator`, `spawn_budget_json`, `permission_policy_json`, `soul_snapshot_id`, `soul_digest`, `parent_soul_digest`, `input_generation`, `creation_digest`, `policy_spec_digest`, `creation_profile_ref`, `lineage_kind`, `origin_message_id`, `origin_agent_name`, `effective_workspace_access`, `branch`, `ended_early_turn_id`, `parked_at`, `park_reason`, `park_until`, `later_returned_at`, `instance_id`, `initiator_kind`, `initiator_id`, `failure_seen_at`, `pinned_at`, `pin_position`, `annotation_namespace`, `annotation_key`, `annotation_kind`, `annotation_name`, `annotation_fold`, `annotation_intent`, `annotation_outcome`, `annotation_left`, `stop_actor`, `stop_seq`) SELECT `id`, `profile_id`, `name`, `agent_name`, `provider`, `model`, `reasoning_effort`, `speed`, `acp_options_json`, `speed_resolution_json`, `runtime_status`, `runtime_transition`, `runtime_failure`, `runtime_generation`, `runtime_recovery_json`, `selected_provider`, `selected_model`, `selected_reasoning_effort`, `selected_speed`, `selected_acp_options_json`, `runtime_selection_revision`, `workspace_id`, `scope`, `worktree_id`, `session_type`, `state`, `archived_at`, `acp_session_id`, `stop_reason`, `stop_escalated`, `stop_verification_failed`, `stop_detail`, `subprocess_pid`, `subprocess_started_at`, `last_update_at`, `stall_state`, `stall_reason`, `activity_json`, `attached_to`, `attach_expires_at`, `transcript_epoch`, `pending_permission_count`, `pending_clarify_count`, `attention_revision`, `last_settled_revision`, `last_seen_revision`, `last_seen_at`, `attention_changed_at`, `created_at`, `updated_at`, `failure_kind`, `failure_summary`, `crash_bundle_path`, `parent_session_id`, `root_session_id`, `spawn_depth`, `spawn_role`, `ttl_expires_at`, `auto_stop_on_parent`, `notify_creator`, `spawn_budget_json`, `permission_policy_json`, `soul_snapshot_id`, `soul_digest`, `parent_soul_digest`, `input_generation`, `creation_digest`, `policy_spec_digest`, `creation_profile_ref`, `lineage_kind`, `origin_message_id`, `origin_agent_name`, `effective_workspace_access`, `branch`, `ended_early_turn_id`, `parked_at`, `park_reason`, `park_until`, `later_returned_at`, `instance_id`, `initiator_kind`, `initiator_id`, `failure_seen_at`, `pinned_at`, `pin_position`, `annotation_namespace`, `annotation_key`, `annotation_kind`, `annotation_name`, `annotation_fold`, `annotation_intent`, `annotation_outcome`, `annotation_left`, `stop_actor`, `stop_seq` FROM `sessions`;
-- drop trigger "preserve_deleted_session_budget_lineage" before applying its declarative change
DROP TRIGGER IF EXISTS `preserve_deleted_session_budget_lineage`;
-- drop trigger "sessions_profile_owner_active" before applying its declarative change
DROP TRIGGER IF EXISTS `sessions_profile_owner_active`;
-- drop trigger "sessions_profile_owner_immutable" before applying its declarative change
DROP TRIGGER IF EXISTS `sessions_profile_owner_immutable`;
-- drop trigger "sessions_workspace_insert_guard" before applying its declarative change
DROP TRIGGER IF EXISTS `sessions_workspace_insert_guard`;
-- drop trigger "sessions_workspace_update_guard" before applying its declarative change
DROP TRIGGER IF EXISTS `sessions_workspace_update_guard`;
-- drop trigger "trg_sessions_archive_insert_guard" before applying its declarative change
DROP TRIGGER IF EXISTS `trg_sessions_archive_insert_guard`;
-- drop trigger "trg_sessions_archive_update_guard" before applying its declarative change
DROP TRIGGER IF EXISTS `trg_sessions_archive_update_guard`;
-- drop trigger "trg_sessions_failure_seen_reset" before applying its declarative change
DROP TRIGGER IF EXISTS `trg_sessions_failure_seen_reset`;
-- drop trigger "trg_sessions_later_insert_guard" before applying its declarative change
DROP TRIGGER IF EXISTS `trg_sessions_later_insert_guard`;
-- drop trigger "trg_sessions_later_update_guard" before applying its declarative change
DROP TRIGGER IF EXISTS `trg_sessions_later_update_guard`;
-- drop trigger "workspace_scope_cleanup_after_delete" before applying its declarative change
DROP TRIGGER IF EXISTS `workspace_scope_cleanup_after_delete`;
-- drop "sessions" table after copying rows
DROP TABLE `sessions`;
-- rename temporary table "new_sessions" to "sessions"
ALTER TABLE `new_sessions` RENAME TO `sessions`;
-- create index "sessions_workspace_id_id" to table: "sessions"
CREATE UNIQUE INDEX `sessions_workspace_id_id` ON `sessions` (`workspace_id`, `id`);
-- create index "idx_sessions_attach_lock" to table: "sessions"
CREATE INDEX `idx_sessions_attach_lock` ON `sessions` (`attached_to`, `attach_expires_at`);
-- create index "idx_sessions_pinned" to table: "sessions"
CREATE INDEX `idx_sessions_pinned` ON `sessions` (`pinned_at`, `id`) WHERE pinned_at IS NOT NULL;
-- create index "idx_sessions_global_catalog_recent" to table: "sessions"
CREATE INDEX `idx_sessions_global_catalog_recent` ON `sessions` (`archived_at`, `updated_at` DESC, `created_at` DESC, `id` DESC);
-- create index "idx_sessions_global_catalog_activity" to table: "sessions"
CREATE INDEX idx_sessions_global_catalog_activity
 ON sessions(archived_at, COALESCE(last_update_at, updated_at) DESC, updated_at DESC, created_at DESC, id DESC);
-- create index "idx_sessions_global_catalog_attention" to table: "sessions"
CREATE INDEX idx_sessions_global_catalog_attention
 ON sessions(archived_at, (CASE
 WHEN (stop_verification_failed = 1 AND state <> 'stopped')
 OR pending_credential_count > 0 OR pending_permission_count > 0 OR pending_clarify_count > 0
 OR (trim(COALESCE(failure_kind, '')) IN ('permission_failure', 'provider_auth_failure') AND state <> 'stopped')
 OR (state = 'stopped' AND trim(COALESCE(failure_kind, '')) <> '' AND trim(COALESCE(failure_kind, '')) <> 'cancellation'
 AND failure_seen_at IS NULL)
 OR (state = 'stopped' AND later_returned_at IS NOT NULL)
 OR (state = 'active' AND ended_early_turn_id <> '' AND trim(COALESCE(stall_state, '')) <> 'stalled'
 AND trim(COALESCE(json_extract(CASE WHEN json_valid(activity_json) THEN activity_json ELSE '{}' END, '$.turn_id'), '')) = '') THEN 0
 WHEN state = 'active' AND trim(COALESCE(stall_state, '')) <> 'stalled'
 AND trim(COALESCE(json_extract(CASE WHEN json_valid(activity_json) THEN activity_json ELSE '{}' END, '$.turn_id'), '')) = ''
 AND last_settled_revision > last_seen_revision THEN 1
 ELSE 2 END), COALESCE(attention_changed_at, updated_at) DESC, updated_at DESC, created_at DESC, id DESC);
-- create index "idx_sessions_catalog_activity" to table: "sessions"
CREATE INDEX idx_sessions_catalog_activity
			ON sessions(
				workspace_id, state, COALESCE(last_update_at, updated_at) DESC,
				updated_at DESC, created_at DESC, id DESC
			);
-- create index "idx_sessions_profile_catalog_activity" to table: "sessions"
CREATE INDEX idx_sessions_profile_catalog_activity
			ON sessions(
				profile_id, workspace_id, state, COALESCE(last_update_at, updated_at) DESC,
				updated_at DESC, created_at DESC, id DESC
			);
-- create index "idx_sessions_catalog_recent" to table: "sessions"
CREATE INDEX `idx_sessions_catalog_recent` ON `sessions` (`workspace_id`, `state`, `updated_at` DESC, `created_at` DESC, `id` DESC);
-- create index "idx_sessions_profile_catalog_recent" to table: "sessions"
CREATE INDEX `idx_sessions_profile_catalog_recent` ON `sessions` (`profile_id`, `workspace_id`, `state`, `updated_at` DESC, `created_at` DESC, `id` DESC);
-- create index "idx_sessions_profile_workspace_active_recent" to table: "sessions"
CREATE INDEX `idx_sessions_profile_workspace_active_recent` ON `sessions` (`profile_id`, `workspace_id`, `updated_at` DESC, `created_at` DESC, `id` DESC) WHERE archived_at IS NULL AND parked_at IS NULL;
-- create index "idx_sessions_profile_active_recent" to table: "sessions"
CREATE INDEX `idx_sessions_profile_active_recent` ON `sessions` (`profile_id`, `updated_at` DESC, `created_at` DESC, `id` DESC) WHERE archived_at IS NULL AND parked_at IS NULL;
-- create index "idx_sessions_global_catalog_navigator" to table: "sessions"
CREATE INDEX idx_sessions_global_catalog_navigator
 ON sessions(archived_at, (CASE
 WHEN stop_verification_failed = 1 AND state <> 'stopped' THEN 0
 WHEN state = 'stopped' AND trim(COALESCE(failure_kind, '')) NOT IN ('', 'cancellation')
 THEN (CASE WHEN failure_seen_at IS NULL OR pending_credential_count > 0 OR later_returned_at IS NOT NULL THEN 0 ELSE 3 END)
 WHEN pending_credential_count > 0 OR pending_permission_count > 0 OR trim(COALESCE(failure_kind, '')) IN ('permission_failure', 'provider_auth_failure') THEN 0
 WHEN pending_clarify_count > 0 THEN 0
 WHEN state = 'stopped' AND later_returned_at IS NOT NULL THEN 0
 WHEN state = 'stopped' THEN 3
 WHEN trim(COALESCE(stall_state, '')) = 'stalled' THEN 3
 WHEN state IN ('starting', 'stopping') OR trim(COALESCE(json_extract(CASE WHEN json_valid(activity_json) THEN activity_json ELSE '{}' END, '$.turn_id'), '')) <> '' THEN 2
 WHEN state = 'active' AND ended_early_turn_id <> '' THEN 0
 WHEN state = 'active' AND last_settled_revision > last_seen_revision THEN 1
 ELSE 3 END), COALESCE(attention_changed_at, updated_at) DESC, id ASC);
-- create index "idx_sessions_profile_global_catalog_navigator" to table: "sessions"
CREATE INDEX idx_sessions_profile_global_catalog_navigator
 ON sessions(profile_id, archived_at, (CASE
 WHEN stop_verification_failed = 1 AND state <> 'stopped' THEN 0
 WHEN state = 'stopped' AND trim(COALESCE(failure_kind, '')) NOT IN ('', 'cancellation')
 THEN (CASE WHEN failure_seen_at IS NULL OR pending_credential_count > 0 OR later_returned_at IS NOT NULL THEN 0 ELSE 3 END)
 WHEN pending_credential_count > 0 OR pending_permission_count > 0 OR trim(COALESCE(failure_kind, '')) IN ('permission_failure', 'provider_auth_failure') THEN 0
 WHEN pending_clarify_count > 0 THEN 0
 WHEN state = 'stopped' AND later_returned_at IS NOT NULL THEN 0
 WHEN state = 'stopped' THEN 3
 WHEN trim(COALESCE(stall_state, '')) = 'stalled' THEN 3
 WHEN state IN ('starting', 'stopping') OR trim(COALESCE(json_extract(CASE WHEN json_valid(activity_json) THEN activity_json ELSE '{}' END, '$.turn_id'), '')) <> '' THEN 2
 WHEN state = 'active' AND ended_early_turn_id <> '' THEN 0
 WHEN state = 'active' AND last_settled_revision > last_seen_revision THEN 1
 ELSE 3 END), COALESCE(attention_changed_at, updated_at) DESC, id ASC);
-- create index "idx_sessions_workspace_catalog_navigator" to table: "sessions"
CREATE INDEX idx_sessions_workspace_catalog_navigator
 ON sessions(workspace_id, archived_at, (CASE
 WHEN stop_verification_failed = 1 AND state <> 'stopped' THEN 0
 WHEN state = 'stopped' AND trim(COALESCE(failure_kind, '')) NOT IN ('', 'cancellation')
 THEN (CASE WHEN failure_seen_at IS NULL OR pending_credential_count > 0 OR later_returned_at IS NOT NULL THEN 0 ELSE 3 END)
 WHEN pending_credential_count > 0 OR pending_permission_count > 0 OR trim(COALESCE(failure_kind, '')) IN ('permission_failure', 'provider_auth_failure') THEN 0
 WHEN pending_clarify_count > 0 THEN 0
 WHEN state = 'stopped' AND later_returned_at IS NOT NULL THEN 0
 WHEN state = 'stopped' THEN 3
 WHEN trim(COALESCE(stall_state, '')) = 'stalled' THEN 3
 WHEN state IN ('starting', 'stopping') OR trim(COALESCE(json_extract(CASE WHEN json_valid(activity_json) THEN activity_json ELSE '{}' END, '$.turn_id'), '')) <> '' THEN 2
 WHEN state = 'active' AND ended_early_turn_id <> '' THEN 0
 WHEN state = 'active' AND last_settled_revision > last_seen_revision THEN 1
 ELSE 3 END), COALESCE(attention_changed_at, updated_at) DESC, id ASC);
-- create index "idx_sessions_profile_workspace_catalog_navigator" to table: "sessions"
CREATE INDEX idx_sessions_profile_workspace_catalog_navigator
 ON sessions(profile_id, workspace_id, archived_at, (CASE
 WHEN stop_verification_failed = 1 AND state <> 'stopped' THEN 0
 WHEN state = 'stopped' AND trim(COALESCE(failure_kind, '')) NOT IN ('', 'cancellation')
 THEN (CASE WHEN failure_seen_at IS NULL OR pending_credential_count > 0 OR later_returned_at IS NOT NULL THEN 0 ELSE 3 END)
 WHEN pending_credential_count > 0 OR pending_permission_count > 0 OR trim(COALESCE(failure_kind, '')) IN ('permission_failure', 'provider_auth_failure') THEN 0
 WHEN pending_clarify_count > 0 THEN 0
 WHEN state = 'stopped' AND later_returned_at IS NOT NULL THEN 0
 WHEN state = 'stopped' THEN 3
 WHEN trim(COALESCE(stall_state, '')) = 'stalled' THEN 3
 WHEN state IN ('starting', 'stopping') OR trim(COALESCE(json_extract(CASE WHEN json_valid(activity_json) THEN activity_json ELSE '{}' END, '$.turn_id'), '')) <> '' THEN 2
 WHEN state = 'active' AND ended_early_turn_id <> '' THEN 0
 WHEN state = 'active' AND last_settled_revision > last_seen_revision THEN 1
 ELSE 3 END), COALESCE(attention_changed_at, updated_at) DESC, id ASC);
-- create index "idx_sessions_catalog_created" to table: "sessions"
CREATE INDEX `idx_sessions_catalog_created` ON `sessions` (`workspace_id`, `archived_at`, `created_at` DESC, `id` DESC);
-- create index "idx_sessions_profile_catalog_created" to table: "sessions"
CREATE INDEX `idx_sessions_profile_catalog_created` ON `sessions` (`profile_id`, `workspace_id`, `archived_at`, `created_at` DESC, `id` DESC);
-- create index "idx_sessions_catalog_archive_recent" to table: "sessions"
CREATE INDEX `idx_sessions_catalog_archive_recent` ON `sessions` (`workspace_id`, `archived_at`, `state`, `updated_at` DESC, `created_at` DESC, `id` DESC);
-- create index "idx_sessions_profile_catalog_archive_recent" to table: "sessions"
CREATE INDEX `idx_sessions_profile_catalog_archive_recent` ON `sessions` (`profile_id`, `workspace_id`, `archived_at`, `state`, `updated_at` DESC, `created_at` DESC, `id` DESC);
-- create index "idx_sessions_parent" to table: "sessions"
CREATE INDEX `idx_sessions_parent` ON `sessions` (`parent_session_id`, `workspace_id`, `profile_id`, `lineage_kind`, `id`, `name`, `worktree_id`, `branch`) WHERE parent_session_id IS NOT NULL;
-- create index "idx_sessions_side" to table: "sessions"
CREATE INDEX `idx_sessions_side` ON `sessions` (`lineage_kind`) WHERE lineage_kind = 'side';
-- create index "idx_sessions_resumable" to table: "sessions"
CREATE INDEX `idx_sessions_resumable` ON `sessions` (`state`, `failure_kind`, `last_update_at`, `updated_at`);
-- create index "idx_sessions_failure_summary" to table: "sessions"
CREATE INDEX `idx_sessions_failure_summary` ON `sessions` (`updated_at` DESC, `created_at` DESC, `id` DESC, `profile_id`, `failure_kind`) WHERE failure_kind IS NOT NULL AND failure_kind <> '';
-- create index "idx_sessions_root" to table: "sessions"
CREATE INDEX `idx_sessions_root` ON `sessions` (`root_session_id`);
-- create index "idx_sessions_soul_snapshot" to table: "sessions"
CREATE INDEX `idx_sessions_soul_snapshot` ON `sessions` (`soul_snapshot_id`);
-- create index "idx_sessions_spawn_role" to table: "sessions"
CREATE INDEX `idx_sessions_spawn_role` ON `sessions` (`spawn_role`);
-- create index "idx_sessions_type_depth" to table: "sessions"
CREATE INDEX `idx_sessions_type_depth` ON `sessions` (`session_type`, `spawn_depth`);
-- create index "idx_sessions_worktree" to table: "sessions"
CREATE INDEX `idx_sessions_worktree` ON `sessions` (`worktree_id`) WHERE worktree_id IS NOT NULL;
-- create index "idx_sessions_later_due" to table: "sessions"
CREATE INDEX `idx_sessions_later_due` ON `sessions` (`park_until`) WHERE parked_at IS NOT NULL AND park_until IS NOT NULL;
-- create index "idx_sessions_annotation_identity" to table: "sessions"
CREATE UNIQUE INDEX `idx_sessions_annotation_identity` ON `sessions` (`workspace_id`, `profile_id`, `annotation_namespace`, `annotation_key`, `annotation_name`) WHERE annotation_namespace IS NOT NULL;
-- create index "idx_sessions_annotation_group" to table: "sessions"
CREATE INDEX `idx_sessions_annotation_group` ON `sessions` (`annotation_namespace`, `annotation_key`);
-- create index "idx_sessions_label_scope" to table: "sessions"
CREATE UNIQUE INDEX `idx_sessions_label_scope` ON `sessions` (`profile_id`, `workspace_id`, `id`);
-- create "credential_sources" table
CREATE TABLE `credential_sources` (`profile_id` text NULL, `source_id` text NOT NULL, `kind` text NOT NULL, `token_ref` text NOT NULL, `vaults_json` text NOT NULL, `last_error_code` text NOT NULL DEFAULT '', `connected_at` integer NOT NULL, `checked_at` integer NOT NULL, `last_read_at` integer NULL, PRIMARY KEY (`profile_id`), CONSTRAINT `0` FOREIGN KEY (`profile_id`) REFERENCES `profiles` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (kind = 'onepassword'), CHECK (json_valid(vaults_json)));
-- create index "credential_sources_source_id" to table: "credential_sources"
CREATE UNIQUE INDEX `credential_sources_source_id` ON `credential_sources` (`source_id`);
-- create "credential_admission" table
CREATE TABLE `credential_admission` (`id` integer NULL, `authority_id` text NOT NULL, `generation` integer NOT NULL DEFAULT 1, `state` text NOT NULL, PRIMARY KEY (`id`), CHECK (id = 1), CHECK (state IN ('open', 'done')));
-- create "credential_approval_keys" table
CREATE TABLE `credential_approval_keys` (`key_id` text NULL, `device_id` text NOT NULL, `generation` integer NOT NULL, `device_kind` text NOT NULL, `device_name` text NOT NULL, `proof` text NOT NULL, `key_thumbprint` text NOT NULL, `public_key` blob NOT NULL, `credential_id` text NULL, `rp_id` text NOT NULL DEFAULT '', `origin` text NOT NULL DEFAULT '', `subject` blob NOT NULL, `state` text NOT NULL, `created_at` integer NOT NULL, `expires_at` integer NULL, `confirmed_at` integer NULL, `confirmed_by` text NOT NULL DEFAULT '', `confirm_jti` text NOT NULL DEFAULT '', `last_used_at` integer NULL, `revoked_at` integer NULL, PRIMARY KEY (`key_id`), CHECK (device_kind IN ('mobile', 'desktop', 'browser')), CHECK (proof IN ('jws', 'webauthn')), CHECK (state IN ('pending', 'active', 'revoked', 'expired')), CHECK ((proof = 'webauthn') = (credential_id IS NOT NULL)));
-- create index "credential_approval_keys_key_thumbprint" to table: "credential_approval_keys"
CREATE UNIQUE INDEX `credential_approval_keys_key_thumbprint` ON `credential_approval_keys` (`key_thumbprint`);
-- create index "credential_approval_keys_credential_id" to table: "credential_approval_keys"
CREATE UNIQUE INDEX `credential_approval_keys_credential_id` ON `credential_approval_keys` (`credential_id`);
-- create index "idx_credential_keys_slot" to table: "credential_approval_keys"
CREATE UNIQUE INDEX `idx_credential_keys_slot` ON `credential_approval_keys` (`device_id`, `device_kind`, `rp_id`, `state`) WHERE state IN ('pending', 'active');
-- create "credential_requests" table
CREATE TABLE `credential_requests` (`request_id` text NULL, `profile_id` text NOT NULL, `workspace_id` text NOT NULL, `session_id` text NOT NULL, `status` text NOT NULL, `subject` blob NOT NULL, `offered_seconds` text NOT NULL, `subject_digest` text NOT NULL, `fields_json` text NOT NULL, `use_digest` text NOT NULL, `input_request_id` text NOT NULL DEFAULT '', `created_at` integer NOT NULL, `expires_at` integer NOT NULL, `reminder_state` text NOT NULL DEFAULT 'none', `reminder_at` integer NULL, `decided_at` integer NULL, `decided_by` text NOT NULL DEFAULT '', `reason` text NOT NULL DEFAULT '', `decision_jti` text NOT NULL DEFAULT '', `wake_state` text NOT NULL DEFAULT 'none', PRIMARY KEY (`request_id`), CONSTRAINT `0` FOREIGN KEY (`session_id`) REFERENCES `sessions` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (status IN ('pending', 'approved', 'denied', 'expired', 'canceled')), CHECK (json_valid(offered_seconds)), CHECK (json_valid(fields_json)), CHECK (reminder_state IN ('none', 'due', 'sent', 'dropped')), CHECK (wake_state IN ('none', 'due', 'sent', 'dropped')));
-- create index "idx_credential_requests_open" to table: "credential_requests"
CREATE UNIQUE INDEX `idx_credential_requests_open` ON `credential_requests` (`session_id`, `use_digest`) WHERE status = 'pending';
-- create index "idx_credential_requests_due" to table: "credential_requests"
CREATE INDEX `idx_credential_requests_due` ON `credential_requests` (`expires_at`) WHERE status = 'pending';
-- create index "idx_credential_requests_wake" to table: "credential_requests"
CREATE INDEX `idx_credential_requests_wake` ON `credential_requests` (`decided_at`) WHERE wake_state = 'due';
-- create index "idx_credential_requests_session" to table: "credential_requests"
CREATE INDEX `idx_credential_requests_session` ON `credential_requests` (`session_id`, `decided_at`);
-- create "credential_grants" table
CREATE TABLE `credential_grants` (`grant_id` text NULL, `request_id` text NOT NULL, `session_id` text NOT NULL, `scope` text NOT NULL, `fields_json` text NOT NULL, `use_digest` text NOT NULL DEFAULT '', `state` text NOT NULL, `claimed_use_id` text NOT NULL DEFAULT '', `created_at` integer NOT NULL, `expires_at` integer NOT NULL, `ended_at` integer NULL, `ended_by` text NOT NULL DEFAULT '', PRIMARY KEY (`grant_id`), CONSTRAINT `0` FOREIGN KEY (`request_id`) REFERENCES `credential_requests` (`request_id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (scope IN ('once', 'session')), CHECK (json_valid(fields_json)), CHECK (state IN ('active', 'claimed', 'used', 'expired', 'revoked', 'ended')));
-- create index "credential_grants_request_id" to table: "credential_grants"
CREATE UNIQUE INDEX `credential_grants_request_id` ON `credential_grants` (`request_id`);
-- create index "idx_credential_grants_active" to table: "credential_grants"
CREATE INDEX `idx_credential_grants_active` ON `credential_grants` (`session_id`, `expires_at`) WHERE state IN ('active','claimed');
-- create "credential_uses" table
CREATE TABLE `credential_uses` (`use_id` text NULL, `grant_id` text NOT NULL, `session_id` text NOT NULL, `fields_json` text NOT NULL, `destination` text NOT NULL, `terminal_id` text NOT NULL DEFAULT '', `result` text NOT NULL, `error_code` text NOT NULL DEFAULT '', `used_at` integer NOT NULL, PRIMARY KEY (`use_id`), CONSTRAINT `0` FOREIGN KEY (`grant_id`) REFERENCES `credential_grants` (`grant_id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (json_valid(fields_json)), CHECK (result IN ('reading', 'starting', 'delivered', 'failed', 'unknown')));
-- create index "idx_credential_uses_time" to table: "credential_uses"
CREATE INDEX `idx_credential_uses_time` ON `credential_uses` (`used_at`);
-- create "credential_withdrawals" table
CREATE TABLE `credential_withdrawals` (`request_id` text NULL, `profile_id` text NOT NULL, `workspace_id` text NOT NULL, `session_id` text NOT NULL, `deleted_at` integer NOT NULL, PRIMARY KEY (`request_id`));
-- create index "idx_credential_withdrawals_deleted" to table: "credential_withdrawals"
CREATE INDEX `idx_credential_withdrawals_deleted` ON `credential_withdrawals` (`deleted_at`);
-- enable back the enforcement of foreign-keys constraints
PRAGMA foreign_keys = on;
-- apply declarative trigger "preserve_deleted_session_budget_lineage" on table "sessions"
-- +goose StatementBegin
CREATE TRIGGER preserve_deleted_session_budget_lineage
BEFORE DELETE ON sessions
WHEN EXISTS (
    SELECT 1 FROM sessions child WHERE child.parent_session_id = OLD.id
      AND child.profile_id = OLD.profile_id
      AND child.lineage_kind NOT IN ('continue', 'fork', 'provenance', 'side')
)
OR EXISTS (
    SELECT 1 FROM deleted_session_budget_lineage child WHERE child.parent_session_id = OLD.id
      AND child.profile_id = OLD.profile_id
      AND child.lineage_kind NOT IN ('continue', 'fork', 'provenance', 'side')
)
BEGIN
    INSERT INTO deleted_session_budget_lineage(id, profile_id, parent_session_id, instance_id, lineage_kind)
    VALUES (OLD.id, OLD.profile_id, OLD.parent_session_id, OLD.instance_id, OLD.lineage_kind)
    ON CONFLICT(id) DO UPDATE SET profile_id = excluded.profile_id,
        parent_session_id = excluded.parent_session_id, instance_id = excluded.instance_id,
        lineage_kind = excluded.lineage_kind;
END;
-- +goose StatementEnd
-- apply declarative trigger "sessions_profile_owner_active" on table "sessions"
-- +goose StatementBegin
CREATE TRIGGER sessions_profile_owner_active BEFORE INSERT ON sessions BEGIN
	SELECT CASE WHEN NOT EXISTS (SELECT 1 FROM profiles WHERE id = NEW.profile_id AND state = 'active') THEN RAISE(ABORT, 'profile_archived') END;
	SELECT CASE WHEN EXISTS (SELECT 1 FROM profile_lifecycle_ops WHERE profile_id = NEW.profile_id AND status <> 'done') THEN RAISE(ABORT, 'profile_unavailable') END;
END;
-- +goose StatementEnd
-- apply declarative trigger "sessions_profile_owner_immutable" on table "sessions"
-- +goose StatementBegin
CREATE TRIGGER sessions_profile_owner_immutable BEFORE UPDATE OF profile_id ON sessions
WHEN NEW.profile_id <> OLD.profile_id BEGIN SELECT RAISE(ABORT, 'profile_owner_immutable'); END;
-- +goose StatementEnd
-- apply declarative trigger "sessions_workspace_insert_guard" on table "sessions"
-- +goose StatementBegin
CREATE TRIGGER sessions_workspace_insert_guard
BEFORE INSERT ON sessions
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN
	SELECT RAISE(ABORT, 'workspace not found');
END;
-- +goose StatementEnd
-- apply declarative trigger "sessions_workspace_update_guard" on table "sessions"
-- +goose StatementBegin
CREATE TRIGGER sessions_workspace_update_guard
BEFORE UPDATE OF workspace_id ON sessions
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN
	SELECT RAISE(ABORT, 'workspace not found');
END;
-- +goose StatementEnd
-- apply declarative trigger "trg_sessions_archive_insert_guard" on table "sessions"
-- +goose StatementBegin
CREATE TRIGGER trg_sessions_archive_insert_guard
			BEFORE INSERT ON sessions
			WHEN NEW.archived_at IS NOT NULL AND NEW.state != 'stopped'
			BEGIN
				SELECT RAISE(ABORT, 'session is archived');
			END;
-- +goose StatementEnd
-- apply declarative trigger "trg_sessions_archive_update_guard" on table "sessions"
-- +goose StatementBegin
CREATE TRIGGER trg_sessions_archive_update_guard
			BEFORE UPDATE OF state, archived_at ON sessions
			WHEN NEW.archived_at IS NOT NULL AND NEW.state != 'stopped'
			BEGIN
				SELECT RAISE(ABORT, 'session is archived');
			END;
-- +goose StatementEnd
-- apply declarative trigger "trg_sessions_failure_seen_reset" on table "sessions"
-- +goose StatementBegin
CREATE TRIGGER trg_sessions_failure_seen_reset
			AFTER UPDATE OF state, failure_kind, failure_summary ON sessions
			WHEN OLD.failure_seen_at IS NOT NULL AND (NEW.state IS NOT OLD.state
				OR NEW.failure_kind IS NOT OLD.failure_kind OR NEW.failure_summary IS NOT OLD.failure_summary)
			BEGIN
				UPDATE sessions SET failure_seen_at = NULL WHERE id = NEW.id;
			END;
-- +goose StatementEnd
-- apply declarative trigger "trg_sessions_later_insert_guard" on table "sessions"
-- +goose StatementBegin
CREATE TRIGGER trg_sessions_later_insert_guard
			BEFORE INSERT ON sessions
			WHEN NEW.parked_at IS NOT NULL AND (NEW.state != 'stopped' OR NEW.archived_at IS NOT NULL)
			BEGIN
				SELECT RAISE(ABORT, 'session is in later');
			END;
-- +goose StatementEnd
-- apply declarative trigger "trg_sessions_later_update_guard" on table "sessions"
-- +goose StatementBegin
CREATE TRIGGER trg_sessions_later_update_guard
			BEFORE UPDATE OF state, archived_at, parked_at ON sessions
			WHEN NEW.parked_at IS NOT NULL AND (NEW.state != 'stopped' OR NEW.archived_at IS NOT NULL)
			BEGIN
				SELECT RAISE(ABORT, 'session is in later');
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
-- apply declarative trigger "credential_request_deleted" on table "credential_requests"
-- +goose StatementBegin
CREATE TRIGGER credential_request_deleted
BEFORE DELETE ON credential_requests
WHEN OLD.status = 'pending' OR OLD.decided_at >= unixepoch() - 600
BEGIN
 INSERT INTO credential_withdrawals(request_id,profile_id,workspace_id,session_id,deleted_at)
 VALUES(OLD.request_id,OLD.profile_id,OLD.workspace_id,OLD.session_id,unixepoch());
END;
-- +goose StatementEnd
-- apply declarative trigger "credential_session_end" on table "sessions"
-- +goose StatementBegin
CREATE TRIGGER credential_session_end
AFTER UPDATE OF state, stop_reason, archived_at, profile_id ON sessions
WHEN (NEW.state='stopped' AND COALESCE(NEW.stop_reason,'') NOT IN ('shutdown','agent_crashed')
 AND (OLD.state<>'stopped' OR OLD.stop_reason IS NOT NEW.stop_reason)) OR
 (NEW.archived_at IS NOT NULL AND OLD.archived_at IS NULL) OR NEW.profile_id<>OLD.profile_id
BEGIN
 UPDATE credential_requests SET wake_state='dropped' WHERE session_id=NEW.id AND wake_state='due';
 UPDATE credential_requests SET
 status=CASE WHEN expires_at<=unixepoch() THEN 'expired' ELSE 'canceled' END,
 reason=CASE WHEN expires_at<=unixepoch() THEN '' ELSE 'session_ended' END,
 decided_at=unixepoch(),decided_by='system',wake_state='none',
 reminder_state=CASE WHEN reminder_state='due' THEN 'dropped' ELSE reminder_state END
 WHERE session_id=NEW.id AND status='pending';
 UPDATE sessions SET pending_credential_count=0,attention_revision=attention_revision+1,
 attention_changed_at=strftime('%Y-%m-%dT%H:%M:%f000000Z','now')
 WHERE id=NEW.id AND pending_credential_count>0;
 UPDATE credential_grants SET state='ended',ended_at=unixepoch(),ended_by='session_ended'
 WHERE session_id=NEW.id AND state IN ('active','claimed');
END;
-- +goose StatementEnd
