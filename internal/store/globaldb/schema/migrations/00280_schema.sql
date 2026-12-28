-- +goose Up
-- add column "blocker_revision" to table: "sessions"
ALTER TABLE `sessions` ADD COLUMN `blocker_revision` integer NOT NULL DEFAULT 1;
-- add column "blocker_ack_revision" to table: "sessions"
ALTER TABLE `sessions` ADD COLUMN `blocker_ack_revision` integer NOT NULL DEFAULT 0;
-- drop index "idx_sessions_global_catalog_attention" from table: "sessions"
DROP INDEX `idx_sessions_global_catalog_attention`;
-- create index "idx_sessions_global_catalog_attention" to table: "sessions"
CREATE INDEX idx_sessions_global_catalog_attention
 ON sessions(archived_at, (CASE (CASE
 WHEN blocker_ack_revision < blocker_revision AND stop_verification_failed = 1 AND state <> 'stopped' THEN 'needs-attention'
 WHEN state = 'stopped' AND trim(COALESCE(failure_kind, ''))
 NOT IN ('', 'cancellation') THEN (CASE WHEN failure_seen_at IS NULL THEN 'failed'
 WHEN blocker_ack_revision < blocker_revision AND pending_credential_count > 0 THEN 'waiting-for-auth'
 WHEN later_returned_at IS NOT NULL THEN 'needs-attention' ELSE 'stopped' END)
 WHEN blocker_ack_revision < blocker_revision AND (pending_credential_count > 0 OR pending_permission_count > 0
 OR trim(COALESCE(failure_kind, '')) IN ('permission_failure', 'provider_auth_failure')
 OR (state <> 'stopped' AND json_extract(CASE WHEN json_valid(runtime_recovery_json)
 THEN runtime_recovery_json END, '$.reason') = 'provider_auth')) THEN 'waiting-for-auth'
 WHEN blocker_ack_revision < blocker_revision AND pending_clarify_count > 0 THEN 'waiting-for-input'
 WHEN state = 'stopped' AND later_returned_at IS NOT NULL THEN 'needs-attention'
 WHEN state = 'stopped' THEN 'stopped'
 WHEN trim(COALESCE(stall_state, '')) = 'stalled' THEN 'hung'
 WHEN state IN ('starting', 'stopping') OR trim(COALESCE(json_extract(
 CASE WHEN json_valid(activity_json) THEN activity_json ELSE '{}' END, '$.turn_id'), '')) <> '' THEN 'running'
 WHEN state = 'active' AND ended_early_turn_id <> '' THEN 'needs-attention'
 WHEN state = 'active' AND last_settled_revision > last_seen_revision THEN 'done'
 WHEN state = 'active' THEN 'idle'
 ELSE 'unknown' END) WHEN 'needs-attention' THEN 0 WHEN 'waiting-for-auth' THEN 0 WHEN 'waiting-for-input' THEN 0 WHEN 'failed' THEN 0 WHEN 'done' THEN 1 ELSE 2 END), COALESCE(attention_changed_at, updated_at) DESC, updated_at DESC, created_at DESC, id DESC);
-- drop index "idx_sessions_global_catalog_navigator" from table: "sessions"
DROP INDEX `idx_sessions_global_catalog_navigator`;
-- create index "idx_sessions_global_catalog_navigator" to table: "sessions"
CREATE INDEX idx_sessions_global_catalog_navigator
 ON sessions(archived_at, (CASE (CASE
 WHEN blocker_ack_revision < blocker_revision AND stop_verification_failed = 1 AND state <> 'stopped' THEN 'needs-attention'
 WHEN state = 'stopped' AND trim(COALESCE(failure_kind, ''))
 NOT IN ('', 'cancellation') THEN (CASE WHEN failure_seen_at IS NULL THEN 'failed'
 WHEN blocker_ack_revision < blocker_revision AND pending_credential_count > 0 THEN 'waiting-for-auth'
 WHEN later_returned_at IS NOT NULL THEN 'needs-attention' ELSE 'stopped' END)
 WHEN blocker_ack_revision < blocker_revision AND (pending_credential_count > 0 OR pending_permission_count > 0
 OR trim(COALESCE(failure_kind, '')) IN ('permission_failure', 'provider_auth_failure')
 OR (state <> 'stopped' AND json_extract(CASE WHEN json_valid(runtime_recovery_json)
 THEN runtime_recovery_json END, '$.reason') = 'provider_auth')) THEN 'waiting-for-auth'
 WHEN blocker_ack_revision < blocker_revision AND pending_clarify_count > 0 THEN 'waiting-for-input'
 WHEN state = 'stopped' AND later_returned_at IS NOT NULL THEN 'needs-attention'
 WHEN state = 'stopped' THEN 'stopped'
 WHEN trim(COALESCE(stall_state, '')) = 'stalled' THEN 'hung'
 WHEN state IN ('starting', 'stopping') OR trim(COALESCE(json_extract(
 CASE WHEN json_valid(activity_json) THEN activity_json ELSE '{}' END, '$.turn_id'), '')) <> '' THEN 'running'
 WHEN state = 'active' AND ended_early_turn_id <> '' THEN 'needs-attention'
 WHEN state = 'active' AND last_settled_revision > last_seen_revision THEN 'done'
 WHEN state = 'active' THEN 'idle'
 ELSE 'unknown' END) WHEN 'needs-attention' THEN 0 WHEN 'waiting-for-auth' THEN 0 WHEN 'waiting-for-input' THEN 0 WHEN 'failed' THEN 0 WHEN 'done' THEN 1 WHEN 'running' THEN 2 ELSE 3 END), COALESCE(attention_changed_at, updated_at) DESC, id ASC);
-- drop index "idx_sessions_profile_global_catalog_navigator" from table: "sessions"
DROP INDEX `idx_sessions_profile_global_catalog_navigator`;
-- create index "idx_sessions_profile_global_catalog_navigator" to table: "sessions"
CREATE INDEX idx_sessions_profile_global_catalog_navigator
 ON sessions(profile_id, archived_at, (CASE (CASE
 WHEN blocker_ack_revision < blocker_revision AND stop_verification_failed = 1 AND state <> 'stopped' THEN 'needs-attention'
 WHEN state = 'stopped' AND trim(COALESCE(failure_kind, ''))
 NOT IN ('', 'cancellation') THEN (CASE WHEN failure_seen_at IS NULL THEN 'failed'
 WHEN blocker_ack_revision < blocker_revision AND pending_credential_count > 0 THEN 'waiting-for-auth'
 WHEN later_returned_at IS NOT NULL THEN 'needs-attention' ELSE 'stopped' END)
 WHEN blocker_ack_revision < blocker_revision AND (pending_credential_count > 0 OR pending_permission_count > 0
 OR trim(COALESCE(failure_kind, '')) IN ('permission_failure', 'provider_auth_failure')
 OR (state <> 'stopped' AND json_extract(CASE WHEN json_valid(runtime_recovery_json)
 THEN runtime_recovery_json END, '$.reason') = 'provider_auth')) THEN 'waiting-for-auth'
 WHEN blocker_ack_revision < blocker_revision AND pending_clarify_count > 0 THEN 'waiting-for-input'
 WHEN state = 'stopped' AND later_returned_at IS NOT NULL THEN 'needs-attention'
 WHEN state = 'stopped' THEN 'stopped'
 WHEN trim(COALESCE(stall_state, '')) = 'stalled' THEN 'hung'
 WHEN state IN ('starting', 'stopping') OR trim(COALESCE(json_extract(
 CASE WHEN json_valid(activity_json) THEN activity_json ELSE '{}' END, '$.turn_id'), '')) <> '' THEN 'running'
 WHEN state = 'active' AND ended_early_turn_id <> '' THEN 'needs-attention'
 WHEN state = 'active' AND last_settled_revision > last_seen_revision THEN 'done'
 WHEN state = 'active' THEN 'idle'
 ELSE 'unknown' END) WHEN 'needs-attention' THEN 0 WHEN 'waiting-for-auth' THEN 0 WHEN 'waiting-for-input' THEN 0 WHEN 'failed' THEN 0 WHEN 'done' THEN 1 WHEN 'running' THEN 2 ELSE 3 END), COALESCE(attention_changed_at, updated_at) DESC, id ASC);
-- drop index "idx_sessions_workspace_catalog_navigator" from table: "sessions"
DROP INDEX `idx_sessions_workspace_catalog_navigator`;
-- create index "idx_sessions_workspace_catalog_navigator" to table: "sessions"
CREATE INDEX idx_sessions_workspace_catalog_navigator
 ON sessions(workspace_id, archived_at, (CASE (CASE
 WHEN blocker_ack_revision < blocker_revision AND stop_verification_failed = 1 AND state <> 'stopped' THEN 'needs-attention'
 WHEN state = 'stopped' AND trim(COALESCE(failure_kind, ''))
 NOT IN ('', 'cancellation') THEN (CASE WHEN failure_seen_at IS NULL THEN 'failed'
 WHEN blocker_ack_revision < blocker_revision AND pending_credential_count > 0 THEN 'waiting-for-auth'
 WHEN later_returned_at IS NOT NULL THEN 'needs-attention' ELSE 'stopped' END)
 WHEN blocker_ack_revision < blocker_revision AND (pending_credential_count > 0 OR pending_permission_count > 0
 OR trim(COALESCE(failure_kind, '')) IN ('permission_failure', 'provider_auth_failure')
 OR (state <> 'stopped' AND json_extract(CASE WHEN json_valid(runtime_recovery_json)
 THEN runtime_recovery_json END, '$.reason') = 'provider_auth')) THEN 'waiting-for-auth'
 WHEN blocker_ack_revision < blocker_revision AND pending_clarify_count > 0 THEN 'waiting-for-input'
 WHEN state = 'stopped' AND later_returned_at IS NOT NULL THEN 'needs-attention'
 WHEN state = 'stopped' THEN 'stopped'
 WHEN trim(COALESCE(stall_state, '')) = 'stalled' THEN 'hung'
 WHEN state IN ('starting', 'stopping') OR trim(COALESCE(json_extract(
 CASE WHEN json_valid(activity_json) THEN activity_json ELSE '{}' END, '$.turn_id'), '')) <> '' THEN 'running'
 WHEN state = 'active' AND ended_early_turn_id <> '' THEN 'needs-attention'
 WHEN state = 'active' AND last_settled_revision > last_seen_revision THEN 'done'
 WHEN state = 'active' THEN 'idle'
 ELSE 'unknown' END) WHEN 'needs-attention' THEN 0 WHEN 'waiting-for-auth' THEN 0 WHEN 'waiting-for-input' THEN 0 WHEN 'failed' THEN 0 WHEN 'done' THEN 1 WHEN 'running' THEN 2 ELSE 3 END), COALESCE(attention_changed_at, updated_at) DESC, id ASC);
-- drop index "idx_sessions_profile_workspace_catalog_navigator" from table: "sessions"
DROP INDEX `idx_sessions_profile_workspace_catalog_navigator`;
-- create index "idx_sessions_profile_workspace_catalog_navigator" to table: "sessions"
CREATE INDEX idx_sessions_profile_workspace_catalog_navigator
 ON sessions(profile_id, workspace_id, archived_at, (CASE (CASE
 WHEN blocker_ack_revision < blocker_revision AND stop_verification_failed = 1 AND state <> 'stopped' THEN 'needs-attention'
 WHEN state = 'stopped' AND trim(COALESCE(failure_kind, ''))
 NOT IN ('', 'cancellation') THEN (CASE WHEN failure_seen_at IS NULL THEN 'failed'
 WHEN blocker_ack_revision < blocker_revision AND pending_credential_count > 0 THEN 'waiting-for-auth'
 WHEN later_returned_at IS NOT NULL THEN 'needs-attention' ELSE 'stopped' END)
 WHEN blocker_ack_revision < blocker_revision AND (pending_credential_count > 0 OR pending_permission_count > 0
 OR trim(COALESCE(failure_kind, '')) IN ('permission_failure', 'provider_auth_failure')
 OR (state <> 'stopped' AND json_extract(CASE WHEN json_valid(runtime_recovery_json)
 THEN runtime_recovery_json END, '$.reason') = 'provider_auth')) THEN 'waiting-for-auth'
 WHEN blocker_ack_revision < blocker_revision AND pending_clarify_count > 0 THEN 'waiting-for-input'
 WHEN state = 'stopped' AND later_returned_at IS NOT NULL THEN 'needs-attention'
 WHEN state = 'stopped' THEN 'stopped'
 WHEN trim(COALESCE(stall_state, '')) = 'stalled' THEN 'hung'
 WHEN state IN ('starting', 'stopping') OR trim(COALESCE(json_extract(
 CASE WHEN json_valid(activity_json) THEN activity_json ELSE '{}' END, '$.turn_id'), '')) <> '' THEN 'running'
 WHEN state = 'active' AND ended_early_turn_id <> '' THEN 'needs-attention'
 WHEN state = 'active' AND last_settled_revision > last_seen_revision THEN 'done'
 WHEN state = 'active' THEN 'idle'
 ELSE 'unknown' END) WHEN 'needs-attention' THEN 0 WHEN 'waiting-for-auth' THEN 0 WHEN 'waiting-for-input' THEN 0 WHEN 'failed' THEN 0 WHEN 'done' THEN 1 WHEN 'running' THEN 2 ELSE 3 END), COALESCE(attention_changed_at, updated_at) DESC, id ASC);
-- add column "push_acknowledged" to table: "credential_requests"
ALTER TABLE `credential_requests` ADD COLUMN `push_acknowledged` integer NOT NULL DEFAULT 0;
-- create "agent_instance_proposal_seen" table
CREATE TABLE `agent_instance_proposal_seen` (`report_id` text NOT NULL, `proposal_index` integer NOT NULL, PRIMARY KEY (`report_id`, `proposal_index`), CONSTRAINT `0` FOREIGN KEY (`report_id`) REFERENCES `agent_instance_reports` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (proposal_index >= 0));
-- drop trigger "credential_request_deleted" before applying its declarative change
DROP TRIGGER IF EXISTS `credential_request_deleted`;
-- apply declarative trigger "credential_request_deleted" on table "credential_requests"
-- +goose StatementBegin
CREATE TRIGGER credential_request_deleted
BEFORE DELETE ON credential_requests
WHEN OLD.status = 'pending' OR OLD.decided_at >= unixepoch() - 600
BEGIN
 INSERT OR REPLACE INTO credential_withdrawals(request_id,profile_id,workspace_id,session_id,deleted_at)
 VALUES(OLD.request_id,OLD.profile_id,OLD.workspace_id,OLD.session_id,unixepoch());
END;
-- +goose StatementEnd
-- apply declarative trigger "credential_attention_seen" on table "sessions"
-- +goose StatementBegin
CREATE TRIGGER credential_attention_seen
AFTER UPDATE OF blocker_ack_revision ON sessions
WHEN NEW.blocker_ack_revision > OLD.blocker_ack_revision AND NEW.pending_credential_count > 0
BEGIN
 INSERT OR REPLACE INTO credential_withdrawals(request_id,profile_id,workspace_id,session_id,deleted_at)
 SELECT request_id,profile_id,workspace_id,session_id,unixepoch() FROM credential_requests
 WHERE session_id = NEW.id AND status = 'pending' AND push_acknowledged = 0;
 UPDATE credential_requests SET push_acknowledged = 1
 WHERE session_id = NEW.id AND status = 'pending' AND push_acknowledged = 0;
END;
-- +goose StatementEnd
-- apply declarative trigger "proposal_resnooze_resets_seen" on table "agent_instance_proposal_dispositions"
-- +goose StatementBegin
CREATE TRIGGER proposal_resnooze_resets_seen
AFTER UPDATE OF snoozed_until ON agent_instance_proposal_dispositions
WHEN NEW.state = 'snoozed'
BEGIN
 DELETE FROM agent_instance_proposal_seen WHERE report_id = NEW.report_id AND proposal_index = NEW.proposal_index;
END;
-- +goose StatementEnd
-- apply declarative trigger "proposal_snooze_resets_seen" on table "agent_instance_proposal_dispositions"
-- +goose StatementBegin
CREATE TRIGGER proposal_snooze_resets_seen
AFTER INSERT ON agent_instance_proposal_dispositions
WHEN NEW.state = 'snoozed'
BEGIN
 DELETE FROM agent_instance_proposal_seen WHERE report_id = NEW.report_id AND proposal_index = NEW.proposal_index;
END;
-- +goose StatementEnd
-- apply declarative trigger "trg_sessions_blocker_raised" on table "sessions"
-- +goose StatementBegin
CREATE TRIGGER trg_sessions_blocker_raised
AFTER UPDATE OF pending_permission_count, pending_clarify_count, pending_credential_count,
 stop_verification_failed, failure_kind, failure_summary, runtime_recovery_json ON sessions
WHEN NEW.pending_permission_count > OLD.pending_permission_count
 OR NEW.pending_clarify_count > OLD.pending_clarify_count
 OR NEW.pending_credential_count > OLD.pending_credential_count
 OR (NEW.stop_verification_failed = 1 AND OLD.stop_verification_failed = 0)
 OR (NEW.state <> 'stopped' AND NEW.failure_kind IN ('permission_failure','provider_auth_failure')
 AND (OLD.state = 'stopped' OR NEW.failure_kind IS NOT OLD.failure_kind OR NEW.failure_summary IS NOT OLD.failure_summary))
 OR (json_extract(CASE WHEN json_valid(NEW.runtime_recovery_json) THEN NEW.runtime_recovery_json END,'$.reason') = 'provider_auth'
 AND json_extract(NULLIF(NEW.runtime_recovery_json,''),'$.reason','$.generation','$.started_at')
 IS NOT json_extract(CASE WHEN json_valid(OLD.runtime_recovery_json) THEN OLD.runtime_recovery_json END,'$.reason','$.generation','$.started_at'))
BEGIN
 UPDATE sessions SET blocker_revision = blocker_revision + 1 WHERE id = NEW.id;
END;
-- +goose StatementEnd
