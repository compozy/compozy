CREATE TABLE agent_heartbeat_source_outcomes (
    check_id TEXT NOT NULL,
    instance_id TEXT NOT NULL REFERENCES agent_instances(id) ON DELETE CASCADE,
    source_id TEXT NOT NULL,
    polled INTEGER NOT NULL CHECK (polled IN (0, 1)),
    result TEXT NOT NULL,
    items INTEGER NOT NULL DEFAULT 0 CHECK (items >= 0),
    items_missing INTEGER NOT NULL DEFAULT 0 CHECK (items_missing >= 0),
    error_code TEXT NOT NULL DEFAULT '',
    error_detail TEXT NOT NULL DEFAULT '',
    last_success_at TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    PRIMARY KEY (check_id, source_id)
);

CREATE INDEX idx_heartbeat_source_outcomes_instance_created
    ON agent_heartbeat_source_outcomes(instance_id, created_at);
CREATE INDEX idx_heartbeat_source_outcomes_expires
    ON agent_heartbeat_source_outcomes(expires_at);

CREATE TABLE agent_heartbeat_revisions (
			id TEXT PRIMARY KEY,
			workspace_id TEXT NOT NULL,
            profile_id TEXT NOT NULL DEFAULT '00000000000000000000000000',
			agent_name TEXT NOT NULL,
			source_path TEXT NOT NULL,
			operation TEXT NOT NULL CHECK (operation IN ('write', 'delete', 'rollback')),
			previous_digest TEXT,
			new_digest TEXT,
			new_snapshot_id TEXT REFERENCES agent_heartbeat_snapshots(id) ON DELETE SET NULL,
			body TEXT,
			actor_kind TEXT NOT NULL CHECK (actor_kind IN ('user', 'agent', 'extension', 'system')),
			actor_id TEXT NOT NULL,
			created_at TEXT NOT NULL
		);

CREATE TABLE agent_heartbeat_snapshots (
			id TEXT PRIMARY KEY,
			workspace_id TEXT NOT NULL,
            profile_id TEXT NOT NULL DEFAULT '00000000000000000000000000',
			agent_name TEXT NOT NULL,
			source_path TEXT NOT NULL,
			schema_version INTEGER NOT NULL DEFAULT 1,
			digest TEXT NOT NULL,
			config_digest TEXT NOT NULL,
			body TEXT NOT NULL,
			frontmatter_json TEXT NOT NULL,
			resolved_json TEXT NOT NULL,
			diagnostics_json TEXT NOT NULL,
			created_at TEXT NOT NULL,
			UNIQUE (profile_id, workspace_id, agent_name, digest)
		);

CREATE TABLE agent_heartbeat_wake_events (
			sources_asked INTEGER CHECK (sources_asked >= 0),
			source_outcomes_failed INTEGER NOT NULL DEFAULT 0 CHECK (source_outcomes_failed IN (0, 1)),
			id TEXT PRIMARY KEY,
			workspace_id TEXT NOT NULL,
			agent_name TEXT NOT NULL,
			session_id TEXT REFERENCES sessions(id) ON DELETE SET NULL,
			policy_snapshot_id TEXT REFERENCES agent_heartbeat_snapshots(id) ON DELETE SET NULL,
			source TEXT NOT NULL CHECK (source IN ('scheduler', 'manual', 'harness_reentry', 'timer', 'instance_check')),
			result TEXT NOT NULL CHECK (
				result IN ('sent', 'skipped', 'coalesced', 'rate_limited', 'failed', 'quiet', 'cancelled', 'reported')
			),
			reason TEXT NOT NULL CHECK (
				reason IN (
					'wake_sent',
					'heartbeat_disabled',
					'heartbeat_invalid',
					'heartbeat_no_policy',
					'heartbeat_rate_limited',
					'heartbeat_no_eligible_session',
					'cooldown_active',
					'quiet_window',
					'session_not_found',
					'session_unhealthy',
					'session_not_attachable',
					'session_prompt_active',
					'session_prompt_active_race',
					'synthetic_prompt_failed',
					'wake_coalesced',
					'quiet',
					'reported',
					'cancelled',
					'source_poll_in_flight', 'digest_empty',
					'digest_unchanged',
					'policy_disabled',
					'definition_not_always_on',
					'definition_missing',
					'no_slot',
					'hook_cancelled',
					'duplicate_suppressed',
					'triage_unsupported',
					'triage_output_invalid',
					'triage_timeout',
					'triage_interrupted',
					'triage_config_unavailable',
					'triage_failed',
					'incomplete_read',
					'scheduled_briefing',
					'outside_active_days'
				)
			),
			detail TEXT NOT NULL DEFAULT '',
			denied_calls INTEGER NOT NULL DEFAULT 0 CHECK (denied_calls >= 0),
			occurrence_id TEXT NOT NULL DEFAULT '',
 tools_status TEXT NOT NULL DEFAULT 'unavailable',
 instance_id TEXT NOT NULL DEFAULT '',
			synthetic_prompt_id TEXT,
			created_at TEXT NOT NULL,
			expires_at TEXT NOT NULL,
			read_status TEXT NOT NULL DEFAULT '' CHECK (read_status IN ('', 'ok', 'incomplete_read', 'skipped', 'failed')),
			unsatisfied_reads TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(unsatisfied_reads)),
			read_evidence TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(read_evidence))
		);

CREATE TABLE agent_heartbeat_wake_state (
			workspace_id TEXT NOT NULL,
			agent_name TEXT NOT NULL,
			session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
			policy_snapshot_id TEXT REFERENCES agent_heartbeat_snapshots(id) ON DELETE SET NULL,
			last_wake_at TEXT,
			next_allowed_at TEXT,
			coalesced_count INTEGER NOT NULL DEFAULT 0 CHECK (coalesced_count >= 0),
			last_result TEXT NOT NULL CHECK (
				last_result IN ('sent', 'skipped', 'coalesced', 'rate_limited', 'failed')
			),
			last_reason TEXT CHECK (
				last_reason IS NULL OR last_reason IN (
					'wake_sent',
					'heartbeat_disabled',
					'heartbeat_invalid',
					'heartbeat_no_policy',
					'heartbeat_rate_limited',
					'heartbeat_no_eligible_session',
					'cooldown_active',
					'quiet_window',
					'session_not_found',
					'session_unhealthy',
					'session_not_attachable',
					'session_prompt_active',
					'session_prompt_active_race',
					'synthetic_prompt_failed',
					'wake_coalesced'
				)
			),
			updated_at TEXT NOT NULL,
			PRIMARY KEY (workspace_id, agent_name, session_id)
		);

CREATE INDEX idx_agent_heartbeat_revisions_agent_created
			ON agent_heartbeat_revisions(profile_id, workspace_id, agent_name, created_at DESC, id DESC);

CREATE INDEX idx_agent_heartbeat_snapshots_agent_created
			ON agent_heartbeat_snapshots(profile_id, workspace_id, agent_name, created_at DESC, id DESC);

CREATE INDEX idx_agent_heartbeat_wake_events_agent_created
			ON agent_heartbeat_wake_events(workspace_id, agent_name, created_at DESC, id DESC);

CREATE INDEX idx_agent_heartbeat_wake_events_expires
			ON agent_heartbeat_wake_events(expires_at);

CREATE INDEX idx_agent_heartbeat_wake_events_session
            ON agent_heartbeat_wake_events(session_id);

CREATE INDEX idx_agent_heartbeat_wake_state_session
            ON agent_heartbeat_wake_state(session_id);

CREATE INDEX idx_agent_heartbeat_wake_state_next_allowed
			ON agent_heartbeat_wake_state(next_allowed_at, updated_at DESC);
