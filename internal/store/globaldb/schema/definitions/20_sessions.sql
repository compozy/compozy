CREATE TABLE session_input_clear_traces (
    entry_id TEXT PRIMARY KEY REFERENCES session_input_queue(id) ON DELETE CASCADE,
    session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    turn_id TEXT NOT NULL,
    actor_kind TEXT NOT NULL CHECK (length(trim(actor_kind)) > 0),
    actor_id TEXT NOT NULL CHECK (length(trim(actor_id)) > 0),
    queue_generation INTEGER NOT NULL,
    created_at TEXT NOT NULL,
    projected_at TEXT
);

CREATE INDEX idx_session_input_clear_traces_pending
    ON session_input_clear_traces(session_id, created_at, entry_id) WHERE projected_at IS NULL;

CREATE INDEX idx_session_input_clear_traces_session
    ON session_input_clear_traces(session_id);

CREATE TABLE session_creation_profiles (
		profile_ref TEXT PRIMARY KEY CHECK (length(trim(profile_ref)) > 0),
		profile_json TEXT NOT NULL CHECK (json_valid(profile_json)),
		created_at TEXT NOT NULL
	);

CREATE TABLE session_health (
			session_id TEXT PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
			workspace_id TEXT NOT NULL,
			agent_name TEXT NOT NULL,
			state TEXT NOT NULL CHECK (state IN ('idle', 'prompting', 'stopped', 'detached')),
			health TEXT NOT NULL CHECK (health IN ('healthy', 'degraded', 'stale', 'dead', 'unknown')),
			active_prompt BOOLEAN NOT NULL CHECK (active_prompt IN (0, 1)),
			attachable BOOLEAN NOT NULL CHECK (attachable IN (0, 1)),
			eligible_for_wake BOOLEAN NOT NULL CHECK (eligible_for_wake IN (0, 1)),
			ineligibility_reason TEXT,
			last_activity_at TEXT,
			last_presence_at TEXT,
			last_error TEXT,
			updated_at TEXT NOT NULL
		);

CREATE TABLE sessions (
		id             TEXT PRIMARY KEY,
		profile_id     TEXT NOT NULL REFERENCES profiles(id),
		name           TEXT,
		agent_name     TEXT NOT NULL,
		provider       TEXT NOT NULL DEFAULT '',
		model          TEXT NOT NULL DEFAULT '',
		reasoning_effort TEXT NOT NULL DEFAULT '',
		speed          TEXT NOT NULL DEFAULT '',
		acp_options_json TEXT NOT NULL DEFAULT '[]'
			CHECK (json_valid(acp_options_json)),
		speed_resolution_json TEXT NOT NULL DEFAULT '',
		runtime_status TEXT NOT NULL DEFAULT 'unbound',
		runtime_transition TEXT NOT NULL DEFAULT '',
		runtime_failure TEXT NOT NULL DEFAULT '',
		runtime_generation INTEGER NOT NULL DEFAULT 0 CHECK (runtime_generation >= 0),
		runtime_recovery_json TEXT NOT NULL DEFAULT ''
			CHECK (runtime_recovery_json = '' OR json_valid(runtime_recovery_json)),
		selected_provider TEXT NOT NULL DEFAULT '',
		selected_model TEXT NOT NULL DEFAULT '',
		selected_reasoning_effort TEXT NOT NULL DEFAULT '',
		selected_speed TEXT NOT NULL DEFAULT '',
		selected_acp_options_json TEXT NOT NULL DEFAULT '[]'
			CHECK (json_valid(selected_acp_options_json)),
		runtime_selection_revision INTEGER NOT NULL DEFAULT 0,
		workspace_id   TEXT NOT NULL,
		scope          TEXT NOT NULL DEFAULT 'workspace' CHECK (scope IN ('global', 'workspace')),
		worktree_id    TEXT,
		session_type   TEXT NOT NULL DEFAULT 'user',
		state          TEXT NOT NULL,
		archived_at    TEXT,
		acp_session_id TEXT,
		stop_reason    TEXT,
		stop_escalated BOOLEAN NOT NULL DEFAULT FALSE CHECK (stop_escalated IN (0, 1)),
		stop_verification_failed BOOLEAN NOT NULL DEFAULT FALSE CHECK (stop_verification_failed IN (0, 1)),
		stop_detail    TEXT,
		subprocess_pid INTEGER NOT NULL DEFAULT 0,
		subprocess_started_at TEXT,
		last_update_at TEXT,
		stall_state    TEXT NOT NULL DEFAULT '',
		stall_reason   TEXT NOT NULL DEFAULT '',
		activity_json  TEXT NOT NULL DEFAULT '',
		attached_to    TEXT NOT NULL DEFAULT '',
		attach_expires_at TEXT,
		transcript_epoch INTEGER NOT NULL DEFAULT 0,
		pending_permission_count INTEGER NOT NULL DEFAULT 0 CHECK (pending_permission_count >= 0),
		pending_clarify_count INTEGER NOT NULL DEFAULT 0 CHECK (pending_clarify_count >= 0),
		blocker_revision INTEGER NOT NULL DEFAULT 1,
        blocker_ack_revision INTEGER NOT NULL DEFAULT 0,
        attention_revision INTEGER NOT NULL DEFAULT 0 CHECK (attention_revision >= 0),
		last_settled_revision INTEGER NOT NULL DEFAULT 0 CHECK (last_settled_revision >= 0),
		last_seen_revision INTEGER NOT NULL DEFAULT 0 CHECK (last_seen_revision >= 0),
		last_seen_at TEXT,
		attention_changed_at TEXT,
		created_at     TEXT NOT NULL,
		updated_at     TEXT NOT NULL
	, failure_kind TEXT, failure_summary TEXT NOT NULL DEFAULT '', crash_bundle_path TEXT NOT NULL DEFAULT '', parent_session_id TEXT, root_session_id TEXT, spawn_depth INTEGER NOT NULL DEFAULT 0, spawn_role TEXT, ttl_expires_at TEXT, auto_stop_on_parent BOOLEAN NOT NULL DEFAULT 0, notify_creator BOOLEAN NOT NULL DEFAULT 1, spawn_budget_json TEXT NOT NULL DEFAULT '{}', permission_policy_json TEXT NOT NULL DEFAULT '{}', soul_snapshot_id TEXT
				REFERENCES agent_soul_snapshots(id) ON DELETE SET NULL, soul_digest TEXT NOT NULL DEFAULT '', parent_soul_digest TEXT NOT NULL DEFAULT '', input_generation INTEGER NOT NULL DEFAULT 0, creation_digest TEXT
				CHECK (creation_digest IS NULL OR length(trim(creation_digest)) > 0), policy_spec_digest TEXT
				CHECK (policy_spec_digest IS NULL OR length(trim(policy_spec_digest)) > 0), creation_profile_ref TEXT
				CHECK (creation_profile_ref IS NULL OR length(trim(creation_profile_ref)) > 0), lineage_kind TEXT NOT NULL DEFAULT ''
				CHECK (lineage_kind IN ('', 'provenance', 'spawn', 'continue', 'fork', 'recovery', 'side', 'move')), origin_message_id TEXT, origin_agent_name TEXT NOT NULL DEFAULT '',
		effective_workspace_access TEXT NOT NULL DEFAULT '',
		branch TEXT NOT NULL DEFAULT '',
		ended_early_turn_id TEXT NOT NULL DEFAULT '',
		parked_at TEXT,
		park_reason TEXT NOT NULL DEFAULT '',
		park_until TEXT,
		later_returned_at TEXT,
		instance_id TEXT,
		initiator_kind TEXT NOT NULL DEFAULT '',
		initiator_id TEXT NOT NULL DEFAULT '',
		failure_seen_at TEXT,
		pinned_at TEXT,
		-- Manual order of the Pinned section: the smallest position leads, and a new pin takes
		-- one below the current smallest. Pin sets it and unpin clears it with pinned_at.
		pin_position INTEGER,
		pending_credential_count INTEGER NOT NULL DEFAULT 0 CHECK (pending_credential_count >= 0),
		started_by_kind TEXT NOT NULL DEFAULT '',
		started_by_computer_id TEXT NOT NULL DEFAULT '',
		started_by_name TEXT NOT NULL DEFAULT '',
		started_by_session_id TEXT NOT NULL DEFAULT '',
		started_by_workspace_id TEXT NOT NULL DEFAULT '',
		started_by_profile_id TEXT NOT NULL DEFAULT '',
		started_by_title TEXT NOT NULL DEFAULT '',
		spend_instance_id TEXT NOT NULL DEFAULT '',
		FOREIGN KEY (workspace_id, worktree_id)
			REFERENCES worktrees(workspace_id, id),
		CHECK ((scope = 'workspace') = (workspace_id <> '')),
		UNIQUE (workspace_id, id));

CREATE TABLE session_replacements (
	source_session_id TEXT NOT NULL PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
	child_session_id TEXT NOT NULL UNIQUE REFERENCES sessions(id) ON DELETE CASCADE
);

-- Immutable usage receipts are intentionally independent of the sessions FK:
-- quiet instance triage deletes its session after a completed turn, but must
-- never refund the instance or permit the same turn to be counted again.
CREATE TABLE session_derivations (
		workspace_id TEXT NOT NULL,
		idempotency_key TEXT NOT NULL,
		profile_id TEXT NOT NULL,
		request_fingerprint TEXT NOT NULL,
		source_session_id TEXT NOT NULL,
		child_session_id TEXT NOT NULL,
		kind TEXT NOT NULL CHECK (kind IN ('continue', 'fork', 'side')),
		outcome_json TEXT NOT NULL CHECK (json_valid(outcome_json)),
		created_at TEXT NOT NULL,
		child_deleted_at TEXT,
		promoted_at TEXT,
		promoted_from_parent_id TEXT,
		promoted_generation INTEGER
	);

CREATE UNIQUE INDEX idx_session_derivations_project_key ON session_derivations(workspace_id, idempotency_key) WHERE workspace_id <> '';
CREATE UNIQUE INDEX idx_session_derivations_user_key ON session_derivations(profile_id, idempotency_key) WHERE workspace_id = '';

CREATE INDEX idx_session_derivations_source ON session_derivations(source_session_id);

CREATE INDEX idx_session_derivations_child ON session_derivations(child_session_id);

CREATE TABLE session_pending_interactions (
		interaction_id TEXT PRIMARY KEY CHECK (length(trim(interaction_id)) > 0),
		session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
		kind TEXT NOT NULL CHECK (kind IN ('permission', 'clarify')),
		provider_request_id TEXT NOT NULL CHECK (length(trim(provider_request_id)) > 0),
		turn_id TEXT NOT NULL DEFAULT '',
		title TEXT NOT NULL DEFAULT '' CHECK (length(CAST(title AS BLOB)) <= 200),
		payload_json TEXT NOT NULL DEFAULT '{}'
			CHECK (json_valid(payload_json) AND length(CAST(payload_json AS BLOB)) <= CASE
				WHEN kind = 'clarify' AND status = 'resolved' THEN 1048576
				WHEN kind = 'clarify' THEN 524288
				ELSE 4096 END),
		status TEXT NOT NULL CHECK (status IN ('pending', 'orphaned', 'resolved', 'timed_out', 'canceled')),
		created_at TEXT NOT NULL,
		resolved_at TEXT,
		resolution TEXT NOT NULL DEFAULT '' CHECK (length(CAST(resolution AS BLOB)) <= 240),
		resolved_by TEXT NOT NULL DEFAULT '',
		expires_at TEXT
	);

CREATE TABLE token_stats (
		cache_read_tokens INTEGER,
		cache_write_tokens INTEGER,
		id            TEXT PRIMARY KEY,
		session_id    TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
		agent_name    TEXT NOT NULL,
		input_tokens  INTEGER,
		output_tokens INTEGER,
		total_tokens  INTEGER,
		total_cost    REAL,
		cost_currency TEXT,
		cost_status   TEXT NOT NULL DEFAULT 'unknown'
			CHECK (cost_status IN ('actual', 'estimated', 'included', 'unknown')),
		cost_source   TEXT NOT NULL DEFAULT 'none'
			CHECK (cost_source IN ('agent_reported', 'catalog_config', 'models_dev', 'builtin', 'none')),
		turn_count    INTEGER NOT NULL DEFAULT 0,
		updated_at    TEXT NOT NULL
	);

CREATE TABLE token_usage_daily (
		day           TEXT NOT NULL CHECK (length(day) = 10),
		profile_id    TEXT NOT NULL REFERENCES profiles(id),
		workspace_id  TEXT NOT NULL DEFAULT '',
		agent_name    TEXT NOT NULL DEFAULT '',
		input_tokens  INTEGER NOT NULL DEFAULT 0 CHECK (input_tokens >= 0),
		output_tokens INTEGER NOT NULL DEFAULT 0 CHECK (output_tokens >= 0),
		total_tokens  INTEGER NOT NULL DEFAULT 0 CHECK (total_tokens >= 0),
		total_cost    REAL,
		cost_currency TEXT,
		cost_status   TEXT NOT NULL DEFAULT 'unknown'
			CHECK (cost_status IN ('actual', 'estimated', 'included', 'unknown')),
		cost_source   TEXT NOT NULL DEFAULT 'none'
			CHECK (cost_source IN ('agent_reported', 'catalog_config', 'models_dev', 'builtin', 'none')),
		turn_count    INTEGER NOT NULL DEFAULT 0 CHECK (turn_count >= 0),
		updated_at    TEXT NOT NULL,
		PRIMARY KEY (day, profile_id, workspace_id, agent_name)
	);

CREATE INDEX idx_token_usage_daily_profile_day
	ON token_usage_daily (profile_id, day);

CREATE INDEX idx_session_health_wake
			ON session_health(workspace_id, agent_name, eligible_for_wake, active_prompt, attachable);

CREATE INDEX idx_session_health_workspace_agent
			ON session_health(workspace_id, agent_name, health, updated_at DESC);

CREATE INDEX idx_sessions_attach_lock
			ON sessions(attached_to, attach_expires_at);

-- Pinned sessions are few; the sidebar's Pinned read and exclusion stay index-only.
CREATE INDEX idx_sessions_pinned
			ON sessions(pinned_at, id)
			WHERE pinned_at IS NOT NULL;

CREATE INDEX idx_sessions_global_catalog_recent
 ON sessions(archived_at, updated_at DESC, created_at DESC, id DESC);

CREATE INDEX idx_sessions_global_catalog_activity
 ON sessions(archived_at, COALESCE(last_update_at, updated_at) DESC, updated_at DESC, created_at DESC, id DESC);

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

CREATE INDEX idx_sessions_catalog_activity
			ON sessions(
				workspace_id, state, COALESCE(last_update_at, updated_at) DESC,
				updated_at DESC, created_at DESC, id DESC
			);

CREATE INDEX idx_sessions_profile_catalog_activity
			ON sessions(
				profile_id, workspace_id, state, COALESCE(last_update_at, updated_at) DESC,
				updated_at DESC, created_at DESC, id DESC
			);

CREATE INDEX idx_sessions_catalog_recent
			ON sessions(workspace_id, state, updated_at DESC, created_at DESC, id DESC);

CREATE INDEX idx_sessions_profile_catalog_recent
			ON sessions(profile_id, workspace_id, state, updated_at DESC, created_at DESC, id DESC);

CREATE INDEX idx_sessions_profile_workspace_active_recent
			ON sessions(profile_id, workspace_id, updated_at DESC, created_at DESC, id DESC)
			WHERE archived_at IS NULL AND parked_at IS NULL;

CREATE INDEX idx_sessions_profile_active_recent
			ON sessions(profile_id, updated_at DESC, created_at DESC, id DESC)
			WHERE archived_at IS NULL AND parked_at IS NULL;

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

CREATE INDEX idx_sessions_catalog_created
 ON sessions(workspace_id, archived_at, created_at DESC, id DESC);

CREATE INDEX idx_sessions_profile_catalog_created
 ON sessions(profile_id, workspace_id, archived_at, created_at DESC, id DESC);

CREATE INDEX idx_sessions_catalog_archive_recent
			ON sessions(
				workspace_id, archived_at, state, updated_at DESC, created_at DESC, id DESC
			);

CREATE INDEX idx_sessions_profile_catalog_archive_recent
			ON sessions(
				profile_id, workspace_id, archived_at, state, updated_at DESC, created_at DESC, id DESC
			);

CREATE INDEX idx_sessions_parent
			ON sessions(parent_session_id, workspace_id, profile_id, lineage_kind, id, name, worktree_id, branch)
			WHERE parent_session_id IS NOT NULL;
CREATE INDEX idx_sessions_side ON sessions(lineage_kind) WHERE lineage_kind = 'side';
CREATE INDEX idx_session_derivations_side ON session_derivations(kind) WHERE kind = 'side';

CREATE INDEX idx_sessions_resumable
			ON sessions(state, failure_kind, last_update_at, updated_at);

CREATE INDEX idx_sessions_failure_summary
			ON sessions(updated_at DESC, created_at DESC, id DESC, profile_id, failure_kind)
			WHERE failure_kind IS NOT NULL AND failure_kind <> '';

CREATE INDEX idx_sessions_root ON sessions(root_session_id);

CREATE INDEX idx_sessions_soul_snapshot
			ON sessions(soul_snapshot_id);

CREATE INDEX idx_sessions_spawn_role ON sessions(spawn_role);

CREATE INDEX idx_sessions_type_depth ON sessions(session_type, spawn_depth);

CREATE INDEX idx_sessions_worktree ON sessions(worktree_id) WHERE worktree_id IS NOT NULL;

-- Held-input counts join the sessions of one always-on agent instance.
CREATE INDEX idx_sessions_spend_instance
			ON sessions(spend_instance_id, profile_id)
			WHERE spend_instance_id <> '';

CREATE INDEX idx_sessions_instance
			ON sessions(instance_id, profile_id)
			WHERE instance_id IS NOT NULL;

CREATE INDEX idx_session_pending_interactions_session_status
		ON session_pending_interactions(session_id, status, created_at, interaction_id);

CREATE UNIQUE INDEX uq_session_pending_interactions_active_provider_request
		ON session_pending_interactions(session_id, kind, provider_request_id)
		WHERE status IN ('pending', 'orphaned');

CREATE TRIGGER trg_sessions_archive_insert_guard
			BEFORE INSERT ON sessions
			WHEN NEW.archived_at IS NOT NULL AND NEW.state != 'stopped'
			BEGIN
				SELECT RAISE(ABORT, 'session is archived');
			END;

CREATE TRIGGER trg_sessions_archive_update_guard
			BEFORE UPDATE OF state, archived_at ON sessions
			WHEN NEW.archived_at IS NOT NULL AND NEW.state != 'stopped'
			BEGIN
				SELECT RAISE(ABORT, 'session is archived');
			END;

-- A failure the operator marked as seen leaves Needs you until the session
-- changes state or fails differently; either edge raises the next failure again.
CREATE TRIGGER trg_sessions_failure_seen_reset
			AFTER UPDATE OF state, failure_kind, failure_summary ON sessions
			WHEN OLD.failure_seen_at IS NOT NULL AND (NEW.state IS NOT OLD.state
				OR NEW.failure_kind IS NOT OLD.failure_kind OR NEW.failure_summary IS NOT OLD.failure_summary)
			BEGIN
				UPDATE sessions SET failure_seen_at = NULL WHERE id = NEW.id;
			END;

CREATE TRIGGER trg_sessions_later_insert_guard
			BEFORE INSERT ON sessions
			WHEN NEW.parked_at IS NOT NULL AND (NEW.state != 'stopped' OR NEW.archived_at IS NOT NULL)
			BEGIN
				SELECT RAISE(ABORT, 'session is in later');
			END;

CREATE TRIGGER trg_sessions_later_update_guard
			BEFORE UPDATE OF state, archived_at, parked_at ON sessions
			WHEN NEW.parked_at IS NOT NULL AND (NEW.state != 'stopped' OR NEW.archived_at IS NOT NULL)
			BEGIN
				SELECT RAISE(ABORT, 'session is in later');
			END;

CREATE INDEX idx_sessions_later_due ON sessions(park_until)
 WHERE parked_at IS NOT NULL AND park_until IS NOT NULL;

CREATE INDEX idx_token_stats_session ON token_stats(session_id);

CREATE INDEX idx_token_stats_updated ON token_stats(updated_at);

CREATE UNIQUE INDEX idx_token_stats_session_agent ON token_stats(session_id, agent_name);

CREATE INDEX idx_token_usage_daily_workspace ON token_usage_daily(workspace_id, day);

CREATE TABLE session_subagent_wakes (
 wake_message_id TEXT PRIMARY KEY,
 workspace_id TEXT NOT NULL,
 parent_session_id TEXT NOT NULL,
 state TEXT NOT NULL CHECK (state IN ('open','dispatched','settled','canceled')),
 route TEXT NOT NULL CHECK (route IN ('queue','steer')),
 input_entry_id TEXT NOT NULL DEFAULT '',
 steer_requeued INTEGER NOT NULL DEFAULT 0,
 attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL,
 FOREIGN KEY (workspace_id, parent_session_id) REFERENCES sessions(workspace_id,id) ON DELETE CASCADE
);
CREATE INDEX idx_session_subagent_wakes_parent_state ON session_subagent_wakes(parent_session_id,state);
CREATE UNIQUE INDEX uq_session_subagent_wakes_open ON session_subagent_wakes(parent_session_id) WHERE state = 'open';

CREATE TABLE session_subagents (
 id TEXT PRIMARY KEY,
 workspace_id TEXT NOT NULL,
 parent_session_id TEXT NOT NULL,
 parent_turn_id TEXT NOT NULL,
 parent_tool_call_id TEXT NOT NULL DEFAULT '',
 child_session_id TEXT UNIQUE REFERENCES sessions(id) ON DELETE SET NULL,
 origin TEXT NOT NULL CHECK (origin IN ('delegated','provider_native')),
 provider_tool_call_id TEXT NOT NULL DEFAULT '',
 idempotency_key TEXT NOT NULL,
 request_fingerprint TEXT NOT NULL,
 title TEXT NOT NULL CHECK (length(title) <= 512),
 role TEXT NOT NULL DEFAULT 'general',
 task_chars INTEGER NOT NULL,
 pending_task TEXT,
 runtime_agent TEXT NOT NULL DEFAULT '',
 runtime_provider TEXT NOT NULL DEFAULT '',
 runtime_model TEXT NOT NULL DEFAULT '',
 runtime_reasoning_effort TEXT NOT NULL DEFAULT '',
 runtime_speed TEXT NOT NULL DEFAULT '',
 depth INTEGER NOT NULL CHECK (depth >= 1),
 status TEXT NOT NULL CHECK (status IN ('queued','running','waiting','completed','failed','canceled','interrupted')),
 work_state TEXT NOT NULL CHECK (work_state IN ('working','waiting_for_children','result_available')),
 progress TEXT NOT NULL DEFAULT '' CHECK (length(progress) <= 280),
 result TEXT,
 result_truncated INTEGER NOT NULL DEFAULT 0,
 error TEXT,
 wake_policy TEXT NOT NULL CHECK (wake_policy IN ('always','settled_only')),
 delivery TEXT NOT NULL DEFAULT 'none' CHECK (delivery IN ('none','pending','claimed','delivered','acknowledged','disposed')),
 wake_message_id TEXT REFERENCES session_subagent_wakes(wake_message_id) ON DELETE SET NULL,
 acknowledged_turn_id TEXT NOT NULL DEFAULT '',
 started_at TEXT,
 settled_at TEXT,
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL,
 isolation TEXT NOT NULL DEFAULT 'shared' CHECK (isolation IN ('shared','worktree')),
 worktree_id TEXT,
 worktree_name TEXT,
 worktree_branch TEXT,
 worktree_base_ref TEXT,
 worktree_path TEXT,
 worktree_base_sha TEXT,
 worktree_cleanup TEXT CHECK (worktree_cleanup IN ('pending','done')),
 git_head_sha TEXT,
 git_commits_ahead INTEGER,
 git_dirty_files INTEGER,
 git_observed_at TEXT,
 pr_status TEXT CHECK (pr_status IN ('unknown','none','open','draft','merged','closed')),
 pr_url TEXT,
 pr_number INTEGER,
 child_activity TEXT NOT NULL DEFAULT '' CHECK (child_activity IN ('','working','idle','stopped')),
 usage_total_tokens INTEGER,
 usage_tool_uses INTEGER,
 usage_run_id TEXT NOT NULL DEFAULT '',
 native_resume_seq INTEGER NOT NULL DEFAULT 0,
 labels_json TEXT,
 failure_seen_at TEXT,
 FOREIGN KEY (workspace_id,parent_session_id) REFERENCES sessions(workspace_id,id) ON DELETE CASCADE,
 UNIQUE (parent_session_id,idempotency_key)
);
CREATE INDEX idx_session_subagents_parent_created ON session_subagents(parent_session_id,created_at);
CREATE INDEX idx_session_subagents_workspace_status ON session_subagents(workspace_id,status);
CREATE INDEX idx_session_subagents_workspace_created ON session_subagents(workspace_id,created_at DESC,id DESC);
CREATE INDEX idx_session_subagents_wake_created ON session_subagents(wake_message_id,created_at,id);
CREATE INDEX idx_session_subagents_parent_delivery ON session_subagents(parent_session_id,delivery) WHERE delivery IN ('pending','claimed');
CREATE INDEX idx_session_subagents_provider_tool ON session_subagents(parent_session_id,provider_tool_call_id) WHERE origin = 'provider_native';

CREATE INDEX idx_session_subagents_worktree_cleanup ON session_subagents(worktree_cleanup) WHERE worktree_cleanup = 'pending';
CREATE INDEX idx_session_subagents_live ON session_subagents(origin, created_at, id) WHERE status IN ('queued', 'running', 'waiting');
CREATE INDEX idx_session_subagents_delivery_pending ON session_subagents(created_at, id) WHERE delivery = 'pending';

-- Fence a new delegation failure against single and batch marks already in flight.
CREATE TRIGGER trg_subagent_failure_raised
AFTER UPDATE OF status, failure_seen_at ON session_subagents
WHEN NEW.origin = 'delegated' AND NEW.status = 'failed' AND NEW.failure_seen_at IS NULL
 AND NEW.child_session_id IS NOT NULL
BEGIN
 UPDATE sessions SET attention_revision = attention_revision + 1
 WHERE id = NEW.child_session_id AND workspace_id = NEW.workspace_id;
END;

-- A new runtime failure raises the alert again. A normal stop keeps the mark.
CREATE TRIGGER trg_delegation_failure_on_child_failure
AFTER UPDATE OF state, failure_kind, failure_summary ON sessions
WHEN NEW.state = 'stopped' AND trim(COALESCE(NEW.failure_kind, '')) NOT IN ('', 'cancellation')
 AND (NEW.state IS NOT OLD.state OR NEW.failure_kind IS NOT OLD.failure_kind
  OR NEW.failure_summary IS NOT OLD.failure_summary)
BEGIN
 UPDATE session_subagents SET failure_seen_at = NULL
 WHERE child_session_id = NEW.id AND workspace_id = NEW.workspace_id
 AND origin = 'delegated' AND status = 'failed';
END;

CREATE INDEX idx_token_usage_daily_activity ON token_usage_daily(profile_id, agent_name, workspace_id, day);

-- A one-time, resumable cross-ledger data migration. Fresh databases need no repair.
CREATE TABLE usage_cost_repair_state (
    singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
    pending INTEGER NOT NULL CHECK (pending IN (0, 1))
);

-- The initial revision keeps pre-migration blockers visible. Only a new occurrence advances it.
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
