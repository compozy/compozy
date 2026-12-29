-- +goose Up
ALTER TABLE sessions ADD COLUMN pending_credential_count INTEGER NOT NULL DEFAULT 0 CHECK (pending_credential_count >= 0);
-- drop index "idx_sessions_global_catalog_attention" from table: "sessions"
DROP INDEX `idx_sessions_global_catalog_attention`;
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
-- drop index "idx_sessions_global_catalog_navigator" from table: "sessions"
DROP INDEX `idx_sessions_global_catalog_navigator`;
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
-- drop index "idx_sessions_profile_global_catalog_navigator" from table: "sessions"
DROP INDEX `idx_sessions_profile_global_catalog_navigator`;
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
-- drop index "idx_sessions_workspace_catalog_navigator" from table: "sessions"
DROP INDEX `idx_sessions_workspace_catalog_navigator`;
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
-- drop index "idx_sessions_profile_workspace_catalog_navigator" from table: "sessions"
DROP INDEX `idx_sessions_profile_workspace_catalog_navigator`;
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
