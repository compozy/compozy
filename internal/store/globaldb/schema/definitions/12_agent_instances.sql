CREATE TABLE agent_instances (
    id TEXT PRIMARY KEY,
    profile_id TEXT NOT NULL REFERENCES profiles(id),
    agent_name TEXT NOT NULL,
    workspace_id TEXT NOT NULL DEFAULT '',
    state TEXT NOT NULL CHECK (state IN ('starting', 'active', 'paused')),
    pause_reason TEXT NOT NULL DEFAULT '',
    main_session_id TEXT REFERENCES sessions(id) ON DELETE SET NULL,
    grant_ceiling TEXT NOT NULL DEFAULT '' CHECK (grant_ceiling IN ('', 'unrestricted')),
    permission_ceiling TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(permission_ceiling)),
    checks_enabled INTEGER NOT NULL DEFAULT 1 CHECK (checks_enabled IN (0, 1)),
    depth INTEGER NOT NULL DEFAULT 0 CHECK (depth IN (0, 1)),
    created_by_kind TEXT NOT NULL,
    created_by_id TEXT NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    archived_at TEXT,
    -- Operator-only per-instance skill auto-approve (off by default; agents may only turn it off).
    skill_auto_approve INTEGER NOT NULL DEFAULT 0 CHECK (skill_auto_approve IN (0, 1)),
    creator_limits TEXT NOT NULL DEFAULT '',
    monthly_limit_tokens INTEGER CHECK (monthly_limit_tokens IS NULL OR monthly_limit_tokens >= 0),
    monthly_limit_usd TEXT CHECK (monthly_limit_usd IS NULL OR length(trim(monthly_limit_usd)) > 0),
    follow_ups_enabled INTEGER NOT NULL DEFAULT 1 CHECK (follow_ups_enabled IN (0, 1)),
    auto_memory_enabled INTEGER NOT NULL DEFAULT 1 CHECK (auto_memory_enabled IN (0, 1)),
    ignore_after INTEGER NOT NULL DEFAULT 0,
    owner_generation INTEGER NOT NULL DEFAULT 1 CHECK (owner_generation > 0),
    moved_to_computer_id TEXT NOT NULL DEFAULT '',
    moved_to_computer_name TEXT NOT NULL DEFAULT ''
);

CREATE UNIQUE INDEX idx_agent_instances_live_identity
    ON agent_instances(profile_id, agent_name, workspace_id) WHERE archived_at IS NULL;
CREATE INDEX idx_agent_instances_main_session ON agent_instances(main_session_id);
CREATE INDEX idx_agent_instances_workspace ON agent_instances(workspace_id);

-- Operator-configured, optional per-instance budgets. Decimal-text USD avoids
-- SQLite REAL rounding when the day is assessed against the exact cap.
CREATE TABLE agent_instance_daily_budget_limits (
    instance_id TEXT NOT NULL PRIMARY KEY REFERENCES agent_instances(id) ON DELETE CASCADE,
    token_cap INTEGER CHECK (token_cap IS NULL OR token_cap >= 0),
    usd_cap TEXT CHECK (usd_cap IS NULL OR length(trim(usd_cap)) > 0),
    updated_at TEXT NOT NULL
);

-- A warning is reserved once per local-day window independently of whether
-- the instance later pauses or the daemon restarts.
CREATE TABLE agent_instance_daily_budget_notices (
    instance_id TEXT NOT NULL REFERENCES agent_instances(id) ON DELETE CASCADE,
    day TEXT NOT NULL CHECK (length(day) = 10),
    issued_at TEXT NOT NULL,
    PRIMARY KEY (instance_id, day)
);

-- Catalog-only deletion of an unreadable unbudgeted history must not break
-- ordinary cleanup, but a limit enabled later that day cannot claim the old
-- receipts are complete. This durable tombstone rejects retroactive caps.
CREATE TABLE agent_instance_daily_budget_uncertain_days (
    instance_id TEXT NOT NULL REFERENCES agent_instances(id) ON DELETE CASCADE,
    day TEXT NOT NULL CHECK (length(day) = 10),
    source_session_id TEXT NOT NULL,
    recorded_at TEXT NOT NULL,
    PRIMARY KEY (instance_id, day)
);

CREATE TABLE agent_instance_daily_budget_recovery (
    instance_id TEXT NOT NULL PRIMARY KEY REFERENCES agent_instances(id) ON DELETE CASCADE,
    generation INTEGER NOT NULL CHECK (generation > 0),
    pending INTEGER NOT NULL CHECK (pending IN (0, 1)),
    latched INTEGER NOT NULL DEFAULT 0 CHECK (latched IN (0, 1))
);

-- The sum advances atomically with each accepted immutable receipt.
CREATE TABLE agent_instance_daily_budget_usage (
    instance_id TEXT NOT NULL REFERENCES agent_instances(id) ON DELETE CASCADE,
    profile_id TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
    day TEXT NOT NULL CHECK (length(day) = 10),
    total_tokens INTEGER NOT NULL CHECK (total_tokens >= 0),
    usd_total TEXT,
    has_unpriced_usage INTEGER NOT NULL CHECK (has_unpriced_usage IN (0, 1)),
    invalid INTEGER NOT NULL CHECK (invalid IN (0, 1)),
    PRIMARY KEY (instance_id, profile_id, day)
);

CREATE TABLE agent_instance_reports (
    id TEXT PRIMARY KEY,
    instance_id TEXT NOT NULL REFERENCES agent_instances(id) ON DELETE CASCADE,
    source_key TEXT NOT NULL UNIQUE,
    kind TEXT NOT NULL CHECK (kind IN ('proposal', 'failure', 'approval_expired', 'interrupted', 'rotation_failed', 'rotation_deferred', 'activity', 'delivery_unchecked', 'repeat_stopped')),
    payload TEXT NOT NULL CHECK (json_valid(payload)),
    fingerprint TEXT NOT NULL DEFAULT '',
    state TEXT NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'reserved', 'delivered', 'indeterminate')),
    prompt_admission_id TEXT NOT NULL DEFAULT '',
    event_session_id TEXT NOT NULL DEFAULT '',
    event_seq INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL,
    delivered_at TEXT,
    recovery_noted INTEGER NOT NULL DEFAULT 0 CHECK (recovery_noted IN (0, 1)),
    picks_tracked INTEGER NOT NULL DEFAULT 0 CHECK (picks_tracked IN (0, 1))
);

CREATE INDEX idx_agent_instance_reports_history ON agent_instance_reports(instance_id, created_at, id);
CREATE INDEX idx_agent_instance_reports_pending ON agent_instance_reports(instance_id, state, created_at, id);

CREATE INDEX idx_agent_instance_reports_unnoted ON agent_instance_reports(id)
    WHERE state = 'indeterminate' AND recovery_noted = 0;

CREATE TRIGGER agent_instances_workspace_insert_guard
BEFORE INSERT ON agent_instances
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN
    SELECT RAISE(ABORT, 'workspace not found');
END;

CREATE TRIGGER agent_instances_workspace_update_guard
BEFORE UPDATE OF workspace_id ON agent_instances
WHEN NEW.workspace_id <> '' AND NOT EXISTS (SELECT 1 FROM workspaces WHERE id = NEW.workspace_id)
BEGIN
    SELECT RAISE(ABORT, 'workspace not found');
END;

CREATE TABLE agent_instance_wake_state (
	 sources_asked INTEGER CHECK (sources_asked >= 0),
	 source_outcomes_failed INTEGER NOT NULL DEFAULT 0 CHECK (source_outcomes_failed IN (0, 1)),
    instance_id TEXT PRIMARY KEY REFERENCES agent_instances(id) ON DELETE CASCADE,
    next_wake_at TEXT NOT NULL DEFAULT '',
    last_wake_at TEXT NOT NULL DEFAULT '',
    last_digest TEXT NOT NULL DEFAULT '',
    last_digest_at TEXT NOT NULL DEFAULT '',
    automation_cursor TEXT NOT NULL DEFAULT '',
    unattended_turns INTEGER NOT NULL DEFAULT 0 CHECK (unattended_turns >= 0),
    engaged_at TEXT NOT NULL DEFAULT '',
    events_omitted INTEGER NOT NULL DEFAULT 0 CHECK (events_omitted >= 0),
    quiet_streak INTEGER NOT NULL DEFAULT 0 CHECK (quiet_streak >= 0),
    failure_streak INTEGER NOT NULL DEFAULT 0 CHECK (failure_streak >= 0),
    occurrence_id TEXT NOT NULL DEFAULT '',
    triage_session_id TEXT NOT NULL DEFAULT '',
    occurrence_started_at TEXT NOT NULL DEFAULT '',
    rotation_due_session TEXT NOT NULL DEFAULT '',
    occurrence_cancelled INTEGER NOT NULL DEFAULT 0 CHECK (occurrence_cancelled IN (0, 1)),
    occurrence_day TEXT NOT NULL DEFAULT '',
    occurrence_zone TEXT NOT NULL DEFAULT ''
);

CREATE INDEX idx_agent_instance_wake_state_due ON agent_instance_wake_state(next_wake_at, instance_id);

CREATE TABLE agent_instance_seen (
    instance_id TEXT NOT NULL REFERENCES agent_instances(id) ON DELETE CASCADE,
    operator_id TEXT NOT NULL CHECK (length(operator_id) > 0),
    last_seen_at TEXT NOT NULL,
    PRIMARY KEY (instance_id, operator_id)
);

CREATE TABLE agent_instance_rotation_wait (
    instance_id TEXT PRIMARY KEY REFERENCES agent_instances(id) ON DELETE CASCADE,
    main_session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    started_at TEXT NOT NULL
);


CREATE TABLE agent_instance_paused_runs (
    instance_id TEXT NOT NULL REFERENCES agent_instances(id) ON DELETE CASCADE,
    run_kind TEXT NOT NULL CHECK (run_kind IN ('goal', 'loop')),
    run_id TEXT NOT NULL,
    paused_at TEXT NOT NULL,
    PRIMARY KEY (instance_id, run_kind, run_id)
);

CREATE TABLE agent_skill_reviews (
    id TEXT PRIMARY KEY,
    instance_id TEXT NOT NULL,
    profile_id TEXT NOT NULL,
    workspace_id TEXT NOT NULL DEFAULT '',
    agent_name TEXT NOT NULL DEFAULT '',
    skill_name TEXT NOT NULL,
    digest TEXT NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('pending', 'approved', 'rejected', 'reverted')),
    draft_path TEXT NOT NULL,
    source_session_id TEXT,
    decided_by TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    decided_at TEXT,
    kind TEXT NOT NULL DEFAULT 'new' CHECK (kind IN ('new', 'edit')),
    skill_key TEXT NOT NULL DEFAULT '',
    base_digest TEXT NOT NULL DEFAULT '',
    snapshot_path TEXT NOT NULL DEFAULT '',
    proposed_digest TEXT NOT NULL DEFAULT '',
    installed_digest TEXT NOT NULL DEFAULT '',
    prev_install_marker BLOB,
    lesson TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(lesson)),
    evidence_session_ids TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(evidence_session_ids)),
    decided_via TEXT NOT NULL DEFAULT '' CHECK (decided_via IN ('', 'operator', 'auto_approve')),
    reverted_by TEXT NOT NULL DEFAULT '',
    reverted_at TEXT
);

CREATE INDEX idx_agent_skill_reviews_instance ON agent_skill_reviews(instance_id, state, created_at, id);
CREATE INDEX idx_agent_skill_reviews_scope ON agent_skill_reviews(profile_id, workspace_id, created_at, id);
CREATE INDEX idx_agent_skill_reviews_key ON agent_skill_reviews(skill_key, state);
CREATE INDEX idx_agent_skill_reviews_identity ON agent_skill_reviews(instance_id, skill_name, digest, base_digest, state);

CREATE TABLE agent_instance_events (
    id TEXT PRIMARY KEY,
    instance_id TEXT NOT NULL REFERENCES agent_instances(id) ON DELETE CASCADE,
    trigger_id TEXT NOT NULL,
    run_id TEXT NOT NULL UNIQUE,
    summary TEXT NOT NULL,
    received_at TEXT NOT NULL,
    consumed_at TEXT,
    occurrence_id TEXT,
    source_kind TEXT NOT NULL DEFAULT 'trigger' CHECK (source_kind IN ('trigger', 'job')),
    job_id TEXT NOT NULL DEFAULT '',
    expires_at TEXT,
    author_grant_ceiling TEXT NOT NULL DEFAULT '' CHECK (author_grant_ceiling IN ('', 'unrestricted')),
    delivery_mode TEXT NOT NULL DEFAULT 'check' CHECK (delivery_mode IN ('check', 'report_always')),
    respect_quiet_window INTEGER NOT NULL DEFAULT 1 CHECK (respect_quiet_window IN (0, 1)),
    required_reads TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(required_reads) AND json_type(required_reads) = 'array'),
    attempt_count INTEGER NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    action_id TEXT NOT NULL DEFAULT '',
    action_linked_by TEXT NOT NULL DEFAULT '',
    action_revision TEXT NOT NULL DEFAULT ''
);

CREATE INDEX idx_agent_instance_events_quiet_override
    ON agent_instance_events(instance_id, consumed_at, respect_quiet_window, received_at, id);
CREATE INDEX idx_agent_instance_events_source_unread
    ON agent_instance_events(instance_id, source_kind, consumed_at, received_at, id);
CREATE INDEX idx_agent_instance_events_unread ON agent_instance_events(instance_id, consumed_at, received_at, id);

CREATE TABLE agent_instance_source_states (
    instance_id TEXT NOT NULL REFERENCES agent_instances(id) ON DELETE CASCADE,
    source_id TEXT NOT NULL,
    ref_digest TEXT NOT NULL,
    state_generation INTEGER NOT NULL DEFAULT 0,
    committed_state TEXT CHECK (committed_state IS NULL OR json_valid(committed_state)),
    committed_at TEXT,
    pending_state TEXT CHECK (pending_state IS NULL OR json_valid(pending_state)),
    pending_occurrence_id TEXT,
    last_polled_at TEXT,
    last_success_at TEXT,
    last_item_count INTEGER NOT NULL DEFAULT 0,
    last_error_code TEXT,
    last_error_detail TEXT,
    failure_streak INTEGER NOT NULL DEFAULT 0,
    next_poll_at TEXT,
    updated_at TEXT NOT NULL,
    PRIMARY KEY (instance_id, source_id)
);

CREATE TABLE heartbeat_source_script_approvals (
    profile_id TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
    definition_dir TEXT NOT NULL,
    script_name TEXT NOT NULL,
    sha256 TEXT NOT NULL,
    approved_at TEXT NOT NULL,
    approved_via TEXT NOT NULL CHECK (approved_via IN ('cli', 'web', 'http', 'uds')),
    PRIMARY KEY (profile_id, definition_dir, script_name)
);

CREATE INDEX idx_agent_instances_activity ON agent_instances(profile_id, agent_name, workspace_id);
CREATE INDEX idx_agent_wake_events_activity ON agent_heartbeat_wake_events(instance_id, result, created_at);

CREATE TABLE agent_instance_check_tool_calls (
 instance_id TEXT NOT NULL REFERENCES agent_instances(id) ON DELETE CASCADE,
 occurrence_id TEXT NOT NULL,
 seq INTEGER NOT NULL,
 tool_id TEXT NOT NULL,
 backend TEXT NOT NULL CHECK (backend IN ('native','mcp')),
 mcp_server TEXT,
 access TEXT NOT NULL CHECK (access IN ('read','write')),
 decision TEXT NOT NULL CHECK (decision IN ('allowed','denied')),
 deny_reason TEXT,
 outcome TEXT NOT NULL CHECK (outcome IN ('running','ok','error','cancelled','denied','unknown')),
 effect TEXT NOT NULL CHECK (effect IN ('none','done','maybe')),
 error_code TEXT,
 args_preview TEXT,
 duration_ms INTEGER,
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL,
 matched_read_ids TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(matched_read_ids) AND json_type(matched_read_ids) = 'array'),
 input_digest TEXT NOT NULL DEFAULT '',
 PRIMARY KEY (occurrence_id,seq)
);
CREATE INDEX idx_agent_instance_check_tool_calls_history ON agent_instance_check_tool_calls(instance_id,created_at);

CREATE TABLE agent_instance_proposal_picks (
 report_id TEXT NOT NULL REFERENCES agent_instance_reports(id) ON DELETE CASCADE,
 proposal_index INTEGER NOT NULL,
 instance_id TEXT NOT NULL,
 action_id TEXT,
 actor TEXT NOT NULL CHECK (actor IN ('operator','auto_accept')),
 target_session_id TEXT NOT NULL,
 queue_entry_id TEXT REFERENCES session_input_queue(id) ON DELETE SET NULL,
 picked_at TEXT NOT NULL,
 event_id TEXT NOT NULL DEFAULT '',
 PRIMARY KEY (report_id,proposal_index)
);
CREATE UNIQUE INDEX idx_agent_instance_proposal_picks_event
 ON agent_instance_proposal_picks(event_id) WHERE event_id <> '';
CREATE INDEX idx_agent_instance_proposal_picks_daily ON agent_instance_proposal_picks(instance_id,actor,picked_at);

CREATE TABLE heartbeat_authority_approvals (
 notified_sha256 TEXT NOT NULL DEFAULT '',
 profile_id TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
 definition_dir TEXT NOT NULL,
 sha256 TEXT NOT NULL,
 approved_at TEXT NOT NULL,
 approved_via TEXT NOT NULL CHECK (approved_via IN ('cli','web','http','uds')),
 PRIMARY KEY (profile_id,definition_dir)
);

CREATE TABLE agent_instance_proposal_dispositions (
    report_id TEXT NOT NULL REFERENCES agent_instance_reports(id) ON DELETE CASCADE,
    proposal_index INTEGER NOT NULL CHECK (proposal_index >= 0),
    instance_id TEXT NOT NULL REFERENCES agent_instances(id) ON DELETE CASCADE,
    state TEXT NOT NULL CHECK (state IN ('dismissed', 'snoozed')),
    snoozed_until TEXT,
    actor TEXT NOT NULL CHECK (actor IN ('operator')),
    updated_at TEXT NOT NULL,
    PRIMARY KEY (report_id, proposal_index),
    CHECK (
        (state = 'dismissed' AND snoozed_until IS NULL) OR
        (state = 'snoozed' AND snoozed_until IS NOT NULL AND length(trim(snoozed_until)) > 0)
    )
);
CREATE INDEX idx_agent_instance_proposal_dispositions_active
    ON agent_instance_proposal_dispositions(instance_id, state, snoozed_until);

-- A snoozed proposal returns as a new occurrence even after the expiry worker deletes its disposition.
CREATE TABLE agent_instance_proposal_seen (
    report_id TEXT NOT NULL REFERENCES agent_instance_reports(id) ON DELETE CASCADE,
    proposal_index INTEGER NOT NULL CHECK (proposal_index >= 0),
    PRIMARY KEY (report_id, proposal_index)
);

CREATE TRIGGER proposal_snooze_resets_seen
AFTER INSERT ON agent_instance_proposal_dispositions
WHEN NEW.state = 'snoozed'
BEGIN
 DELETE FROM agent_instance_proposal_seen WHERE report_id = NEW.report_id AND proposal_index = NEW.proposal_index;
END;

CREATE TRIGGER proposal_resnooze_resets_seen
AFTER UPDATE OF snoozed_until ON agent_instance_proposal_dispositions
WHEN NEW.state = 'snoozed'
BEGIN
 DELETE FROM agent_instance_proposal_seen WHERE report_id = NEW.report_id AND proposal_index = NEW.proposal_index;
END;

CREATE TABLE agent_instance_check_previews (
    occurrence_id TEXT PRIMARY KEY,
    instance_id TEXT NOT NULL REFERENCES agent_instances(id) ON DELETE CASCADE,
    triage_session_id TEXT NOT NULL DEFAULT '',
    state TEXT NOT NULL CHECK (state IN ('running', 'finished')),
    result TEXT NOT NULL DEFAULT '' CHECK (result IN ('', 'quiet', 'proposal', 'activity', 'failed', 'skipped')),
    reason TEXT NOT NULL DEFAULT '',
    read_status TEXT NOT NULL DEFAULT '' CHECK (read_status IN ('', 'ok', 'incomplete_read', 'failed', 'skipped')),
    required_reads TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(required_reads)),
    unsatisfied_reads TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(unsatisfied_reads)),
    read_evidence TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(read_evidence)),
    preview_proposals TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(preview_proposals)),
    preview_summary TEXT,
    created_at TEXT NOT NULL,
    expires_at TEXT NOT NULL
);
CREATE UNIQUE INDEX idx_agent_instance_check_previews_live_session
    ON agent_instance_check_previews(triage_session_id) WHERE state = 'running' AND triage_session_id <> '';
CREATE INDEX idx_agent_instance_check_previews_live_instance
    ON agent_instance_check_previews(instance_id, state);
CREATE INDEX idx_agent_instance_check_previews_instance
    ON agent_instance_check_previews(instance_id, created_at DESC);

CREATE TABLE agent_instance_job_read_status (
    job_id TEXT PRIMARY KEY REFERENCES automation_jobs(id) ON DELETE CASCADE,
    instance_id TEXT NOT NULL REFERENCES agent_instances(id) ON DELETE CASCADE,
    last_occurrence_id TEXT NOT NULL DEFAULT '',
    last_run_id TEXT NOT NULL DEFAULT '',
    last_checked_at TEXT NOT NULL DEFAULT '',
    last_verified_at TEXT NOT NULL DEFAULT '',
    last_read_status TEXT NOT NULL DEFAULT '' CHECK (last_read_status IN ('', 'ok', 'briefing', 'incomplete_read', 'skipped', 'failed')),
    last_error_code TEXT NOT NULL DEFAULT '',
    unsatisfied_reads TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(unsatisfied_reads)),
    updated_at TEXT NOT NULL
);
CREATE INDEX idx_agent_instance_job_read_status_instance
    ON agent_instance_job_read_status(instance_id, updated_at DESC);

CREATE TABLE agent_instance_goals (
    id TEXT PRIMARY KEY,
    instance_id TEXT NOT NULL REFERENCES agent_instances(id) ON DELETE CASCADE,
    request_key TEXT NOT NULL CHECK (length(request_key) > 0),
    session_id TEXT NOT NULL UNIQUE,
    run_id TEXT NOT NULL DEFAULT '',
    objective_digest TEXT NOT NULL,
    start_json TEXT NOT NULL DEFAULT '' CHECK (start_json = '' OR json_valid(start_json)),
    start_attempts INTEGER NOT NULL DEFAULT 0 CHECK (start_attempts >= 0),
    cleared INTEGER NOT NULL DEFAULT 0 CHECK (cleared IN (0,1)),
    worktree_id TEXT NOT NULL DEFAULT '',
    branch TEXT NOT NULL DEFAULT '',
    state TEXT NOT NULL CHECK (state IN ('reserved', 'active', 'settled', 'failed')),
    result_report_id TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    settled_at TEXT NOT NULL DEFAULT '',
    UNIQUE (instance_id, request_key)
);
CREATE UNIQUE INDEX uq_instance_open_goal ON agent_instance_goals(instance_id)
    WHERE state IN ('reserved', 'active');
CREATE INDEX idx_instance_goal_history ON agent_instance_goals(instance_id, created_at, id);

CREATE TABLE agent_instance_day_cards (
    instance_id TEXT NOT NULL REFERENCES agent_instances(id) ON DELETE CASCADE,
    day TEXT NOT NULL CHECK (length(day) = 10),
    time_zone TEXT NOT NULL,
    anchor_report_id TEXT NOT NULL,
    revision INTEGER NOT NULL CHECK (revision >= 0),
    sections_json TEXT NOT NULL CHECK (json_valid(sections_json) AND json_type(sections_json) = 'array'),
    checked_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    PRIMARY KEY (instance_id, day)
);

CREATE INDEX idx_agent_instance_day_cards_day ON agent_instance_day_cards(day);

CREATE TABLE agent_instance_day_card_keys (
    instance_id TEXT NOT NULL,
    day TEXT NOT NULL,
    key_digest TEXT NOT NULL,
    PRIMARY KEY (instance_id, day, key_digest),
    FOREIGN KEY (instance_id, day) REFERENCES agent_instance_day_cards(instance_id, day) ON DELETE CASCADE
);

CREATE TABLE agent_notices (
    notice_id TEXT PRIMARY KEY,
    instance_id TEXT NOT NULL REFERENCES agent_instances(id) ON DELETE CASCADE,
    producer TEXT NOT NULL CHECK (producer IN ('report', 'direct')),
    day TEXT NOT NULL CHECK (length(day) = 10),
    decision TEXT NOT NULL CHECK (decision IN ('sent', 'held_kind', 'held_daily', 'none')),
    counted INTEGER NOT NULL CHECK (counted IN (0, 1)),
    at INTEGER NOT NULL
);

CREATE INDEX idx_agent_notices_daily ON agent_notices(instance_id, day, counted);

CREATE TABLE notice_pushes (
    notice_id TEXT PRIMARY KEY,
    collapse_id TEXT NOT NULL,
    instance_id TEXT NOT NULL REFERENCES agent_instances(id) ON DELETE CASCADE,
    profile_id TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
    workspace_id TEXT NOT NULL,
    session_id TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('direct', 'report', 'card', 'summary')),
    title TEXT NOT NULL,
    body TEXT NOT NULL,
    urgent INTEGER NOT NULL CHECK (urgent IN (0, 1)),
    state TEXT NOT NULL DEFAULT 'waiting' CHECK (state IN ('waiting', 'sending', 'sent', 'canceled')),
    reason TEXT NOT NULL DEFAULT '',
    event_id TEXT NOT NULL DEFAULT '',
    recipients_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(recipients_json)),
    created_at INTEGER NOT NULL,
    claimed_at INTEGER NOT NULL DEFAULT 0,
    updated_at INTEGER NOT NULL
);
CREATE INDEX idx_notice_pushes_pending ON notice_pushes(profile_id, state, created_at);
CREATE INDEX idx_notice_pushes_instance ON notice_pushes(instance_id, collapse_id);
