-- +goose Up
-- create index "idx_session_input_queue_pending_quota" to table: "session_input_queue"
CREATE INDEX `idx_session_input_queue_pending_quota` ON `session_input_queue` (`session_id`, `session_generation`, `enqueued_at`, `id`) WHERE quota_wait_json IS NOT NULL AND status IN ('queued','dispatching');
-- add column "open_interruption_state" to table: "sessions"
ALTER TABLE `sessions` ADD COLUMN `open_interruption_state` text NOT NULL DEFAULT '';
-- add column "quota_wait_active" to table: "sessions"
ALTER TABLE `sessions` ADD COLUMN `quota_wait_active` integer NOT NULL DEFAULT 0;
-- Populate the two inputs before SQLite builds the catalog indexes.
UPDATE sessions SET open_interruption_state = (
    SELECT state FROM session_interruptions
    WHERE session_id = sessions.id AND state NOT IN ('continued','closed')
)
WHERE id IN (SELECT session_id FROM session_interruptions WHERE state NOT IN ('continued','closed'));

UPDATE sessions SET quota_wait_active = 1
WHERE id IN (
    SELECT session_id FROM session_input_queue
    WHERE quota_wait_json IS NOT NULL AND status IN ('queued','dispatching')
) AND (
    SELECT json_extract(q.quota_wait_json, '$.attempt') < 5
    FROM session_input_queue q
    WHERE q.session_id = sessions.id AND q.session_generation = sessions.input_generation
      AND q.quota_wait_json IS NOT NULL AND q.status IN ('queued','dispatching')
    ORDER BY q.enqueued_at, q.id LIMIT 1
);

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
 WHEN state = 'stopped' AND quota_wait_active = 1 THEN
 (CASE WHEN later_returned_at IS NOT NULL THEN 'needs-attention' ELSE 'waiting' END)
 WHEN (state = 'stopped' AND (stop_reason = 'shutdown' OR (stop_reason = 'user_canceled' AND trim(stop_actor) = 'daemon' AND trim(stop_detail) = 'daemon stopped by user')) OR state <> 'stopped') AND open_interruption_state <> '' THEN
 (CASE open_interruption_state WHEN 'asking' THEN CASE WHEN archived_at IS NULL AND parked_at IS NULL AND (blocker_revision = 0 OR blocker_ack_revision < blocker_revision) THEN 'waiting-for-input' ELSE 'idle' END
 WHEN 'needs_you' THEN CASE WHEN archived_at IS NULL AND parked_at IS NULL AND (blocker_revision = 0 OR blocker_ack_revision < blocker_revision) THEN 'needs-attention' ELSE 'idle' END
 WHEN 'unchecked' THEN 'idle' ELSE 'waiting' END)
 WHEN blocker_ack_revision < blocker_revision AND (pending_credential_count > 0 OR pending_permission_count > 0
 OR trim(COALESCE(failure_kind, '')) IN ('permission_failure', 'provider_auth_failure')
 OR (state <> 'stopped' AND json_extract(CASE WHEN json_valid(runtime_recovery_json)
 THEN runtime_recovery_json END, '$.reason') = 'provider_auth')) THEN 'waiting-for-auth'
 WHEN blocker_ack_revision < blocker_revision AND pending_clarify_count > 0 THEN 'waiting-for-input'
 WHEN state = 'stopped' AND later_returned_at IS NOT NULL THEN 'needs-attention'
 WHEN state = 'stopped' AND (stop_reason = 'shutdown' OR (stop_reason = 'user_canceled' AND trim(stop_actor) = 'daemon' AND trim(stop_detail) = 'daemon stopped by user')) THEN CASE WHEN last_settled_revision > last_seen_revision THEN 'done' ELSE 'idle' END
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
 WHEN state = 'stopped' AND quota_wait_active = 1 THEN
 (CASE WHEN later_returned_at IS NOT NULL THEN 'needs-attention' ELSE 'waiting' END)
 WHEN (state = 'stopped' AND (stop_reason = 'shutdown' OR (stop_reason = 'user_canceled' AND trim(stop_actor) = 'daemon' AND trim(stop_detail) = 'daemon stopped by user')) OR state <> 'stopped') AND open_interruption_state <> '' THEN
 (CASE open_interruption_state WHEN 'asking' THEN CASE WHEN archived_at IS NULL AND parked_at IS NULL AND (blocker_revision = 0 OR blocker_ack_revision < blocker_revision) THEN 'waiting-for-input' ELSE 'idle' END
 WHEN 'needs_you' THEN CASE WHEN archived_at IS NULL AND parked_at IS NULL AND (blocker_revision = 0 OR blocker_ack_revision < blocker_revision) THEN 'needs-attention' ELSE 'idle' END
 WHEN 'unchecked' THEN 'idle' ELSE 'waiting' END)
 WHEN blocker_ack_revision < blocker_revision AND (pending_credential_count > 0 OR pending_permission_count > 0
 OR trim(COALESCE(failure_kind, '')) IN ('permission_failure', 'provider_auth_failure')
 OR (state <> 'stopped' AND json_extract(CASE WHEN json_valid(runtime_recovery_json)
 THEN runtime_recovery_json END, '$.reason') = 'provider_auth')) THEN 'waiting-for-auth'
 WHEN blocker_ack_revision < blocker_revision AND pending_clarify_count > 0 THEN 'waiting-for-input'
 WHEN state = 'stopped' AND later_returned_at IS NOT NULL THEN 'needs-attention'
 WHEN state = 'stopped' AND (stop_reason = 'shutdown' OR (stop_reason = 'user_canceled' AND trim(stop_actor) = 'daemon' AND trim(stop_detail) = 'daemon stopped by user')) THEN CASE WHEN last_settled_revision > last_seen_revision THEN 'done' ELSE 'idle' END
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
 WHEN state = 'stopped' AND quota_wait_active = 1 THEN
 (CASE WHEN later_returned_at IS NOT NULL THEN 'needs-attention' ELSE 'waiting' END)
 WHEN (state = 'stopped' AND (stop_reason = 'shutdown' OR (stop_reason = 'user_canceled' AND trim(stop_actor) = 'daemon' AND trim(stop_detail) = 'daemon stopped by user')) OR state <> 'stopped') AND open_interruption_state <> '' THEN
 (CASE open_interruption_state WHEN 'asking' THEN CASE WHEN archived_at IS NULL AND parked_at IS NULL AND (blocker_revision = 0 OR blocker_ack_revision < blocker_revision) THEN 'waiting-for-input' ELSE 'idle' END
 WHEN 'needs_you' THEN CASE WHEN archived_at IS NULL AND parked_at IS NULL AND (blocker_revision = 0 OR blocker_ack_revision < blocker_revision) THEN 'needs-attention' ELSE 'idle' END
 WHEN 'unchecked' THEN 'idle' ELSE 'waiting' END)
 WHEN blocker_ack_revision < blocker_revision AND (pending_credential_count > 0 OR pending_permission_count > 0
 OR trim(COALESCE(failure_kind, '')) IN ('permission_failure', 'provider_auth_failure')
 OR (state <> 'stopped' AND json_extract(CASE WHEN json_valid(runtime_recovery_json)
 THEN runtime_recovery_json END, '$.reason') = 'provider_auth')) THEN 'waiting-for-auth'
 WHEN blocker_ack_revision < blocker_revision AND pending_clarify_count > 0 THEN 'waiting-for-input'
 WHEN state = 'stopped' AND later_returned_at IS NOT NULL THEN 'needs-attention'
 WHEN state = 'stopped' AND (stop_reason = 'shutdown' OR (stop_reason = 'user_canceled' AND trim(stop_actor) = 'daemon' AND trim(stop_detail) = 'daemon stopped by user')) THEN CASE WHEN last_settled_revision > last_seen_revision THEN 'done' ELSE 'idle' END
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
 WHEN state = 'stopped' AND quota_wait_active = 1 THEN
 (CASE WHEN later_returned_at IS NOT NULL THEN 'needs-attention' ELSE 'waiting' END)
 WHEN (state = 'stopped' AND (stop_reason = 'shutdown' OR (stop_reason = 'user_canceled' AND trim(stop_actor) = 'daemon' AND trim(stop_detail) = 'daemon stopped by user')) OR state <> 'stopped') AND open_interruption_state <> '' THEN
 (CASE open_interruption_state WHEN 'asking' THEN CASE WHEN archived_at IS NULL AND parked_at IS NULL AND (blocker_revision = 0 OR blocker_ack_revision < blocker_revision) THEN 'waiting-for-input' ELSE 'idle' END
 WHEN 'needs_you' THEN CASE WHEN archived_at IS NULL AND parked_at IS NULL AND (blocker_revision = 0 OR blocker_ack_revision < blocker_revision) THEN 'needs-attention' ELSE 'idle' END
 WHEN 'unchecked' THEN 'idle' ELSE 'waiting' END)
 WHEN blocker_ack_revision < blocker_revision AND (pending_credential_count > 0 OR pending_permission_count > 0
 OR trim(COALESCE(failure_kind, '')) IN ('permission_failure', 'provider_auth_failure')
 OR (state <> 'stopped' AND json_extract(CASE WHEN json_valid(runtime_recovery_json)
 THEN runtime_recovery_json END, '$.reason') = 'provider_auth')) THEN 'waiting-for-auth'
 WHEN blocker_ack_revision < blocker_revision AND pending_clarify_count > 0 THEN 'waiting-for-input'
 WHEN state = 'stopped' AND later_returned_at IS NOT NULL THEN 'needs-attention'
 WHEN state = 'stopped' AND (stop_reason = 'shutdown' OR (stop_reason = 'user_canceled' AND trim(stop_actor) = 'daemon' AND trim(stop_detail) = 'daemon stopped by user')) THEN CASE WHEN last_settled_revision > last_seen_revision THEN 'done' ELSE 'idle' END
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
 WHEN state = 'stopped' AND quota_wait_active = 1 THEN
 (CASE WHEN later_returned_at IS NOT NULL THEN 'needs-attention' ELSE 'waiting' END)
 WHEN (state = 'stopped' AND (stop_reason = 'shutdown' OR (stop_reason = 'user_canceled' AND trim(stop_actor) = 'daemon' AND trim(stop_detail) = 'daemon stopped by user')) OR state <> 'stopped') AND open_interruption_state <> '' THEN
 (CASE open_interruption_state WHEN 'asking' THEN CASE WHEN archived_at IS NULL AND parked_at IS NULL AND (blocker_revision = 0 OR blocker_ack_revision < blocker_revision) THEN 'waiting-for-input' ELSE 'idle' END
 WHEN 'needs_you' THEN CASE WHEN archived_at IS NULL AND parked_at IS NULL AND (blocker_revision = 0 OR blocker_ack_revision < blocker_revision) THEN 'needs-attention' ELSE 'idle' END
 WHEN 'unchecked' THEN 'idle' ELSE 'waiting' END)
 WHEN blocker_ack_revision < blocker_revision AND (pending_credential_count > 0 OR pending_permission_count > 0
 OR trim(COALESCE(failure_kind, '')) IN ('permission_failure', 'provider_auth_failure')
 OR (state <> 'stopped' AND json_extract(CASE WHEN json_valid(runtime_recovery_json)
 THEN runtime_recovery_json END, '$.reason') = 'provider_auth')) THEN 'waiting-for-auth'
 WHEN blocker_ack_revision < blocker_revision AND pending_clarify_count > 0 THEN 'waiting-for-input'
 WHEN state = 'stopped' AND later_returned_at IS NOT NULL THEN 'needs-attention'
 WHEN state = 'stopped' AND (stop_reason = 'shutdown' OR (stop_reason = 'user_canceled' AND trim(stop_actor) = 'daemon' AND trim(stop_detail) = 'daemon stopped by user')) THEN CASE WHEN last_settled_revision > last_seen_revision THEN 'done' ELSE 'idle' END
 WHEN state = 'stopped' THEN 'stopped'
 WHEN trim(COALESCE(stall_state, '')) = 'stalled' THEN 'hung'
 WHEN state IN ('starting', 'stopping') OR trim(COALESCE(json_extract(
 CASE WHEN json_valid(activity_json) THEN activity_json ELSE '{}' END, '$.turn_id'), '')) <> '' THEN 'running'
 WHEN state = 'active' AND ended_early_turn_id <> '' THEN 'needs-attention'
 WHEN state = 'active' AND last_settled_revision > last_seen_revision THEN 'done'
 WHEN state = 'active' THEN 'idle'
 ELSE 'unknown' END) WHEN 'needs-attention' THEN 0 WHEN 'waiting-for-auth' THEN 0 WHEN 'waiting-for-input' THEN 0 WHEN 'failed' THEN 0 WHEN 'done' THEN 1 WHEN 'running' THEN 2 ELSE 3 END), COALESCE(attention_changed_at, updated_at) DESC, id ASC);
-- apply declarative trigger "session_interruption_catalog_delete" on table "session_interruptions"
-- +goose StatementBegin
CREATE TRIGGER session_interruption_catalog_delete AFTER DELETE ON session_interruptions
WHEN OLD.state NOT IN ('continued','closed')
BEGIN
    UPDATE sessions SET open_interruption_state = ''
    WHERE id = OLD.session_id AND open_interruption_state <> '';
END;
-- +goose StatementEnd
-- apply declarative trigger "session_interruption_catalog_insert" on table "session_interruptions"
-- +goose StatementBegin
CREATE TRIGGER session_interruption_catalog_insert AFTER INSERT ON session_interruptions
WHEN NEW.state NOT IN ('continued','closed')
BEGIN
    UPDATE sessions SET open_interruption_state = NEW.state
    WHERE id = NEW.session_id AND open_interruption_state <> NEW.state;
END;
-- +goose StatementEnd
-- apply declarative trigger "session_interruption_catalog_update" on table "session_interruptions"
-- +goose StatementBegin
CREATE TRIGGER session_interruption_catalog_update AFTER UPDATE OF state, session_id ON session_interruptions
WHEN OLD.state <> NEW.state OR OLD.session_id <> NEW.session_id
BEGIN
    UPDATE sessions SET open_interruption_state = ''
    WHERE id = OLD.session_id AND OLD.state NOT IN ('continued','closed')
      AND (OLD.session_id <> NEW.session_id OR NEW.state IN ('continued','closed'))
      AND open_interruption_state <> '';
    UPDATE sessions SET open_interruption_state = NEW.state
    WHERE id = NEW.session_id AND NEW.state NOT IN ('continued','closed')
      AND open_interruption_state <> NEW.state;
END;
-- +goose StatementEnd
-- apply declarative trigger "session_quota_catalog_delete" on table "session_input_queue"
-- +goose StatementBegin
CREATE TRIGGER session_quota_catalog_delete
AFTER DELETE ON session_input_queue
WHEN OLD.quota_wait_json IS NOT NULL AND OLD.status IN ('queued','dispatching')
BEGIN
    UPDATE sessions SET quota_wait_active = NOT quota_wait_active
    WHERE id = OLD.session_id AND quota_wait_active <> COALESCE((
        SELECT json_extract(q.quota_wait_json, '$.attempt') < 5
        FROM session_input_queue q
        WHERE q.session_id = sessions.id AND q.session_generation = sessions.input_generation
          AND q.quota_wait_json IS NOT NULL AND q.status IN ('queued','dispatching')
        ORDER BY q.enqueued_at, q.id LIMIT 1
    ), 0);
END;
-- +goose StatementEnd
-- apply declarative trigger "session_quota_catalog_insert" on table "session_input_queue"
-- +goose StatementBegin
CREATE TRIGGER session_quota_catalog_insert
AFTER INSERT ON session_input_queue
WHEN NEW.quota_wait_json IS NOT NULL AND NEW.status IN ('queued','dispatching')
BEGIN
    UPDATE sessions SET quota_wait_active = NOT quota_wait_active
    WHERE id = NEW.session_id AND quota_wait_active <> COALESCE((
        SELECT json_extract(q.quota_wait_json, '$.attempt') < 5
        FROM session_input_queue q
        WHERE q.session_id = sessions.id AND q.session_generation = sessions.input_generation
          AND q.quota_wait_json IS NOT NULL AND q.status IN ('queued','dispatching')
        ORDER BY q.enqueued_at, q.id LIMIT 1
    ), 0);
END;
-- +goose StatementEnd
-- apply declarative trigger "session_quota_catalog_session" on table "sessions"
-- +goose StatementBegin
CREATE TRIGGER session_quota_catalog_session
AFTER UPDATE OF input_generation ON sessions
WHEN OLD.input_generation <> NEW.input_generation
BEGIN
    UPDATE sessions SET quota_wait_active = NOT quota_wait_active
    WHERE id = NEW.id AND quota_wait_active <> COALESCE((
        SELECT json_extract(q.quota_wait_json, '$.attempt') < 5
        FROM session_input_queue q
        WHERE q.session_id = sessions.id AND q.session_generation = sessions.input_generation
          AND q.quota_wait_json IS NOT NULL AND q.status IN ('queued','dispatching')
        ORDER BY q.enqueued_at, q.id LIMIT 1
    ), 0);
END;
-- +goose StatementEnd
-- apply declarative trigger "session_quota_catalog_update" on table "session_input_queue"
-- +goose StatementBegin
CREATE TRIGGER session_quota_catalog_update
AFTER UPDATE OF session_id, session_generation, status, quota_wait_json, enqueued_at, id ON session_input_queue
WHEN (OLD.quota_wait_json IS NOT NULL AND OLD.status IN ('queued','dispatching'))
  OR (NEW.quota_wait_json IS NOT NULL AND NEW.status IN ('queued','dispatching'))
BEGIN
    UPDATE sessions SET quota_wait_active = NOT quota_wait_active
    WHERE id IN (OLD.session_id, NEW.session_id) AND quota_wait_active <> COALESCE((
        SELECT json_extract(q.quota_wait_json, '$.attempt') < 5
        FROM session_input_queue q
        WHERE q.session_id = sessions.id AND q.session_generation = sessions.input_generation
          AND q.quota_wait_json IS NOT NULL AND q.status IN ('queued','dispatching')
        ORDER BY q.enqueued_at, q.id LIMIT 1
    ), 0);
END;
-- +goose StatementEnd
