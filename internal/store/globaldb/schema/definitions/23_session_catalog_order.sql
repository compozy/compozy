ALTER TABLE sessions ADD COLUMN open_interruption_state TEXT NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN quota_wait_active INTEGER NOT NULL DEFAULT 0;

-- These expressions must match sessionCatalogBadgeSQL so SQLite can use the index for the page order.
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
