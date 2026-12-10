-- +goose Up
-- disable the enforcement of foreign-keys constraints
PRAGMA foreign_keys = off;
-- create "new_sessions" table
CREATE TABLE `new_sessions` (`id` text NULL, `profile_id` text NOT NULL, `name` text NULL, `agent_name` text NOT NULL, `provider` text NOT NULL DEFAULT '', `model` text NOT NULL DEFAULT '', `reasoning_effort` text NOT NULL DEFAULT '', `speed` text NOT NULL DEFAULT '', `acp_options_json` text NOT NULL DEFAULT '[]', `speed_resolution_json` text NOT NULL DEFAULT '', `runtime_status` text NOT NULL DEFAULT 'unbound', `runtime_transition` text NOT NULL DEFAULT '', `runtime_failure` text NOT NULL DEFAULT '', `runtime_generation` integer NOT NULL DEFAULT 0, `runtime_recovery_json` text NOT NULL DEFAULT '', `selected_provider` text NOT NULL DEFAULT '', `selected_model` text NOT NULL DEFAULT '', `selected_reasoning_effort` text NOT NULL DEFAULT '', `selected_speed` text NOT NULL DEFAULT '', `selected_acp_options_json` text NOT NULL DEFAULT '[]', `runtime_selection_revision` integer NOT NULL DEFAULT 0, `workspace_id` text NOT NULL, `scope` text NOT NULL DEFAULT 'workspace', `worktree_id` text NULL, `session_type` text NOT NULL DEFAULT 'user', `state` text NOT NULL, `archived_at` text NULL, `acp_session_id` text NULL, `stop_reason` text NULL, `stop_escalated` boolean NOT NULL DEFAULT FALSE, `stop_verification_failed` boolean NOT NULL DEFAULT FALSE, `stop_detail` text NULL, `subprocess_pid` integer NOT NULL DEFAULT 0, `subprocess_started_at` text NULL, `last_update_at` text NULL, `stall_state` text NOT NULL DEFAULT '', `stall_reason` text NOT NULL DEFAULT '', `activity_json` text NOT NULL DEFAULT '', `attached_to` text NOT NULL DEFAULT '', `attach_expires_at` text NULL, `transcript_epoch` integer NOT NULL DEFAULT 0, `pending_permission_count` integer NOT NULL DEFAULT 0, `pending_clarify_count` integer NOT NULL DEFAULT 0, `attention_revision` integer NOT NULL DEFAULT 0, `last_settled_revision` integer NOT NULL DEFAULT 0, `last_seen_revision` integer NOT NULL DEFAULT 0, `last_seen_at` text NULL, `attention_changed_at` text NULL, `created_at` text NOT NULL, `updated_at` text NOT NULL, `failure_kind` text NULL, `failure_summary` text NOT NULL DEFAULT '', `crash_bundle_path` text NOT NULL DEFAULT '', `parent_session_id` text NULL, `root_session_id` text NULL, `spawn_depth` integer NOT NULL DEFAULT 0, `spawn_role` text NULL, `ttl_expires_at` text NULL, `auto_stop_on_parent` boolean NOT NULL DEFAULT 0, `notify_creator` boolean NOT NULL DEFAULT 1, `spawn_budget_json` text NOT NULL DEFAULT '{}', `permission_policy_json` text NOT NULL DEFAULT '{}', `soul_snapshot_id` text NULL, `soul_digest` text NOT NULL DEFAULT '', `parent_soul_digest` text NOT NULL DEFAULT '', `input_generation` integer NOT NULL DEFAULT 0, `creation_digest` text NULL, `policy_spec_digest` text NULL, `creation_profile_ref` text NULL, `lineage_kind` text NOT NULL DEFAULT '', `origin_message_id` text NULL, `origin_agent_name` text NOT NULL DEFAULT '', `effective_workspace_access` text NOT NULL DEFAULT '', `branch` text NOT NULL DEFAULT '', `ended_early_turn_id` text NOT NULL DEFAULT '', `parked_at` text NULL, `park_reason` text NOT NULL DEFAULT '', `park_until` text NULL, `later_returned_at` text NULL, `instance_id` text NULL, `initiator_kind` text NOT NULL DEFAULT '', `initiator_id` text NOT NULL DEFAULT '', `failure_seen_at` text NULL, `pinned_at` text NULL, `pin_position` integer NULL, `annotation_namespace` text NULL, `annotation_key` text NULL, `annotation_kind` text NULL, `annotation_name` text NULL, `annotation_fold` boolean NOT NULL DEFAULT 0, `annotation_intent` text NULL, `stop_actor` text NULL, `stop_seq` integer NOT NULL DEFAULT 0, PRIMARY KEY (`id`), CONSTRAINT `0` FOREIGN KEY (`workspace_id`, `worktree_id`) REFERENCES `worktrees` (`workspace_id`, `id`) ON UPDATE NO ACTION ON DELETE NO ACTION, CONSTRAINT `1` FOREIGN KEY (`soul_snapshot_id`) REFERENCES `agent_soul_snapshots` (`id`) ON UPDATE NO ACTION ON DELETE SET NULL, CONSTRAINT `2` FOREIGN KEY (`profile_id`) REFERENCES `profiles` (`id`) ON UPDATE NO ACTION ON DELETE NO ACTION, CHECK (json_valid(acp_options_json)), CHECK (runtime_generation >= 0), CHECK (runtime_recovery_json = '' OR json_valid(runtime_recovery_json)), CHECK (json_valid(selected_acp_options_json)), CHECK (scope IN ('global', 'workspace')), CHECK (stop_escalated IN (0, 1)), CHECK (stop_verification_failed IN (0, 1)), CHECK (pending_permission_count >= 0), CHECK (pending_clarify_count >= 0), CHECK (attention_revision >= 0), CHECK (last_settled_revision >= 0), CHECK (last_seen_revision >= 0), CHECK (creation_digest IS NULL OR length(trim(creation_digest)) > 0), CHECK (policy_spec_digest IS NULL OR length(trim(policy_spec_digest)) > 0), CHECK (creation_profile_ref IS NULL OR length(trim(creation_profile_ref)) > 0), CHECK (lineage_kind IN ('', 'provenance', 'spawn', 'continue', 'fork', 'recovery', 'side', 'move')), CHECK ((scope = 'workspace') = (workspace_id <> '')));
-- copy rows from old table "sessions" to new temporary table "new_sessions"
INSERT INTO `new_sessions` (`id`, `profile_id`, `name`, `agent_name`, `provider`, `model`, `reasoning_effort`, `speed`, `acp_options_json`, `speed_resolution_json`, `runtime_status`, `runtime_transition`, `runtime_failure`, `runtime_generation`, `runtime_recovery_json`, `selected_provider`, `selected_model`, `selected_reasoning_effort`, `selected_speed`, `selected_acp_options_json`, `runtime_selection_revision`, `workspace_id`, `scope`, `worktree_id`, `session_type`, `state`, `archived_at`, `acp_session_id`, `stop_reason`, `stop_escalated`, `stop_verification_failed`, `stop_detail`, `subprocess_pid`, `subprocess_started_at`, `last_update_at`, `stall_state`, `stall_reason`, `activity_json`, `attached_to`, `attach_expires_at`, `transcript_epoch`, `pending_permission_count`, `pending_clarify_count`, `attention_revision`, `last_settled_revision`, `last_seen_revision`, `last_seen_at`, `attention_changed_at`, `created_at`, `updated_at`, `failure_kind`, `failure_summary`, `crash_bundle_path`, `parent_session_id`, `root_session_id`, `spawn_depth`, `spawn_role`, `ttl_expires_at`, `auto_stop_on_parent`, `notify_creator`, `spawn_budget_json`, `permission_policy_json`, `soul_snapshot_id`, `soul_digest`, `parent_soul_digest`, `input_generation`, `creation_digest`, `policy_spec_digest`, `creation_profile_ref`, `lineage_kind`, `origin_message_id`, `origin_agent_name`, `effective_workspace_access`, `branch`, `ended_early_turn_id`, `parked_at`, `park_reason`, `park_until`, `later_returned_at`, `instance_id`, `initiator_kind`, `initiator_id`, `failure_seen_at`, `pinned_at`, `pin_position`, `annotation_namespace`, `annotation_key`, `annotation_kind`, `annotation_name`, `annotation_fold`, `annotation_intent`, `stop_actor`, `stop_seq`) SELECT `id`, `profile_id`, `name`, `agent_name`, `provider`, `model`, `reasoning_effort`, `speed`, `acp_options_json`, `speed_resolution_json`, `runtime_status`, `runtime_transition`, `runtime_failure`, `runtime_generation`, `runtime_recovery_json`, `selected_provider`, `selected_model`, `selected_reasoning_effort`, `selected_speed`, `selected_acp_options_json`, `runtime_selection_revision`, `workspace_id`, `scope`, `worktree_id`, `session_type`, `state`, `archived_at`, `acp_session_id`, `stop_reason`, `stop_escalated`, `stop_verification_failed`, `stop_detail`, `subprocess_pid`, `subprocess_started_at`, `last_update_at`, `stall_state`, `stall_reason`, `activity_json`, `attached_to`, `attach_expires_at`, `transcript_epoch`, `pending_permission_count`, `pending_clarify_count`, `attention_revision`, `last_settled_revision`, `last_seen_revision`, `last_seen_at`, `attention_changed_at`, `created_at`, `updated_at`, `failure_kind`, `failure_summary`, `crash_bundle_path`, `parent_session_id`, `root_session_id`, `spawn_depth`, `spawn_role`, `ttl_expires_at`, `auto_stop_on_parent`, `notify_creator`, `spawn_budget_json`, `permission_policy_json`, `soul_snapshot_id`, `soul_digest`, `parent_soul_digest`, `input_generation`, `creation_digest`, `policy_spec_digest`, `creation_profile_ref`, `lineage_kind`, `origin_message_id`, `origin_agent_name`, `effective_workspace_access`, `branch`, `ended_early_turn_id`, `parked_at`, `park_reason`, `park_until`, `later_returned_at`, `instance_id`, `initiator_kind`, `initiator_id`, `failure_seen_at`, `pinned_at`, `pin_position`, `annotation_namespace`, `annotation_key`, `annotation_kind`, `annotation_name`, `annotation_fold`, `annotation_intent`, `stop_actor`, `stop_seq` FROM `sessions`;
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
 OR pending_permission_count > 0 OR pending_clarify_count > 0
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
 THEN (CASE WHEN failure_seen_at IS NULL OR later_returned_at IS NOT NULL THEN 0 ELSE 3 END)
 WHEN pending_permission_count > 0 OR trim(COALESCE(failure_kind, '')) IN ('permission_failure', 'provider_auth_failure') THEN 0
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
 THEN (CASE WHEN failure_seen_at IS NULL OR later_returned_at IS NOT NULL THEN 0 ELSE 3 END)
 WHEN pending_permission_count > 0 OR trim(COALESCE(failure_kind, '')) IN ('permission_failure', 'provider_auth_failure') THEN 0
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
 THEN (CASE WHEN failure_seen_at IS NULL OR later_returned_at IS NOT NULL THEN 0 ELSE 3 END)
 WHEN pending_permission_count > 0 OR trim(COALESCE(failure_kind, '')) IN ('permission_failure', 'provider_auth_failure') THEN 0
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
 THEN (CASE WHEN failure_seen_at IS NULL OR later_returned_at IS NOT NULL THEN 0 ELSE 3 END)
 WHEN pending_permission_count > 0 OR trim(COALESCE(failure_kind, '')) IN ('permission_failure', 'provider_auth_failure') THEN 0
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
CREATE INDEX `idx_sessions_parent` ON `sessions` (`parent_session_id`);
-- create index "idx_sessions_side" to table: "sessions"
CREATE INDEX `idx_sessions_side` ON `sessions` (`lineage_kind`) WHERE lineage_kind = 'side';
-- create index "idx_sessions_resumable" to table: "sessions"
CREATE INDEX `idx_sessions_resumable` ON `sessions` (`state`, `failure_kind`, `last_update_at`, `updated_at`);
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
CREATE UNIQUE INDEX `idx_sessions_annotation_identity` ON `sessions` (`workspace_id`, `annotation_namespace`, `annotation_key`, `annotation_name`) WHERE annotation_namespace IS NOT NULL;
-- create index "idx_sessions_annotation_group" to table: "sessions"
CREATE INDEX `idx_sessions_annotation_group` ON `sessions` (`annotation_namespace`, `annotation_key`);
-- create "session_move_requests" table
CREATE TABLE `session_move_requests` (`request_id` text NOT NULL, `session_id` text NOT NULL, `computer_id` text NOT NULL DEFAULT '', `continuation_prompt` text NOT NULL DEFAULT '', `reason` text NOT NULL DEFAULT '', `status` text NOT NULL, `superseded_by` text NOT NULL DEFAULT '', `move_id` text NOT NULL DEFAULT '', `error_code` text NOT NULL DEFAULT '', `created_at` text NOT NULL, `resolved_at` text NULL, PRIMARY KEY (`request_id`), CONSTRAINT `0` FOREIGN KEY (`session_id`) REFERENCES `sessions` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (status IN ('pending','confirmed','dismissed','dismissed_by_input','superseded','moved','failed','expired')));
-- create index "idx_session_move_requests_open" to table: "session_move_requests"
CREATE UNIQUE INDEX `idx_session_move_requests_open` ON `session_move_requests` (`session_id`) WHERE status IN ('pending','confirmed');
-- create index "idx_session_move_requests_session" to table: "session_move_requests"
CREATE INDEX `idx_session_move_requests_session` ON `session_move_requests` (`session_id`);
-- create "session_move_routes" table
CREATE TABLE `session_move_routes` (`move_id` text NOT NULL, `protocol` text NOT NULL, `source_computer_id` text NOT NULL, `target_computer_id` text NOT NULL, `source_session_id` text NOT NULL, `request_fingerprint` text NOT NULL DEFAULT '', `idempotency_key` text NULL, `adopted` integer NOT NULL DEFAULT 0, `phase` text NOT NULL, `attempt` integer NOT NULL DEFAULT 0, `next_attempt_at` text NULL, `attempts` integer NOT NULL DEFAULT 0, `last_error` text NOT NULL DEFAULT '', `checkpoint_json` text NOT NULL DEFAULT '', `created_at` text NOT NULL, `updated_at` text NOT NULL, PRIMARY KEY (`move_id`), CHECK (adopted IN (0, 1)), CHECK (attempt BETWEEN 0 AND 3));
-- create index "session_move_routes_idempotency_key" to table: "session_move_routes"
CREATE UNIQUE INDEX `session_move_routes_idempotency_key` ON `session_move_routes` (`idempotency_key`);
-- create "session_moves" table
CREATE TABLE `session_moves` (`move_id` text NOT NULL, `role` text NOT NULL, `session_id` text NOT NULL DEFAULT '', `workspace_id` text NOT NULL DEFAULT '', `profile_id` text NOT NULL DEFAULT '', `protocol` text NOT NULL, `phase` text NOT NULL, `pending_reason` text NOT NULL DEFAULT '', `phase_entered_at` text NOT NULL, `deadline_at` text NULL, `setup_allowance_ms` integer NOT NULL DEFAULT 0, `setup_started_at` text NULL, `attempt` integer NOT NULL DEFAULT 0, `prepare_step` text NOT NULL DEFAULT '', `writers_revision` integer NOT NULL DEFAULT 0, `admitted_json` text NOT NULL DEFAULT '', `grant_json` text NOT NULL DEFAULT '', `runtime_resume` text NOT NULL DEFAULT '', `controller_computer_id` text NOT NULL DEFAULT '', `controller_seen_at` text NULL, `generation` integer NOT NULL DEFAULT 1, `chain_root_computer_id` text NOT NULL DEFAULT '', `chain_root_session_id` text NOT NULL DEFAULT '', `source_computer_id` text NOT NULL DEFAULT '', `source_computer_name` text NOT NULL DEFAULT '', `source_session_id` text NOT NULL DEFAULT '', `target_computer_id` text NOT NULL DEFAULT '', `target_computer_name` text NOT NULL DEFAULT '', `target_session_id` text NOT NULL DEFAULT '', `request_fingerprint` text NOT NULL DEFAULT '', `payload_digest` text NOT NULL DEFAULT '', `source_signing_kid` text NOT NULL DEFAULT '', `source_signing_jwk` text NOT NULL DEFAULT '', `decision_token` text NOT NULL DEFAULT '', `snapshot_json` text NOT NULL DEFAULT '', `writers_json` text NOT NULL DEFAULT '', `monitors_json` text NOT NULL DEFAULT '', `owned_resources_json` text NOT NULL DEFAULT '', `prepared_receipt_json` text NOT NULL DEFAULT '', `activation_receipt_json` text NOT NULL DEFAULT '', `worktree_disposition` text NOT NULL DEFAULT '', `worktree_reason` text NOT NULL DEFAULT '', `bundle_path` text NOT NULL DEFAULT '', `retained_until` text NULL, `error_code` text NOT NULL DEFAULT '', `error_message` text NOT NULL DEFAULT '', `created_at` text NOT NULL, `updated_at` text NOT NULL, PRIMARY KEY (`move_id`), CHECK (pending_reason IN ('', 'turn', 'writers_changed')), CHECK (attempt BETWEEN 0 AND 3), CHECK (prepare_step IN ('', 'verifying', 'importing', 'restoring', 'restored', 'setup_running', 'setup_done')), CHECK (runtime_resume IN ('', 'pending', 'resumed', 'failed', 'not_needed')), CHECK (generation > 0), CHECK ((role = 'source' AND phase IN ('pending','freezing','exporting','committed','moved','aborted'))
        OR (role = 'target' AND phase IN ('preparing','prepared','active','aborted','abort_unverified'))));
-- create index "idx_session_moves_open" to table: "session_moves"
CREATE UNIQUE INDEX `idx_session_moves_open` ON `session_moves` (`session_id`, `role`) WHERE session_id <> '' AND phase NOT IN ('moved','active','aborted','abort_unverified');
-- create index "idx_session_moves_phase" to table: "session_moves"
CREATE INDEX `idx_session_moves_phase` ON `session_moves` (`phase`);
-- create index "idx_session_moves_session_latest" to table: "session_moves"
CREATE INDEX `idx_session_moves_session_latest` ON `session_moves` (`session_id`, `created_at` DESC, `move_id` DESC) WHERE session_id <> '';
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
