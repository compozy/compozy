CREATE TABLE action_decisions (
    id TEXT NOT NULL PRIMARY KEY,
    session_id TEXT NOT NULL,
    instance_id TEXT NOT NULL REFERENCES agent_instances(id) ON DELETE CASCADE,
    tool_id TEXT NOT NULL,
    input_digest TEXT NOT NULL,
    verdict TEXT NOT NULL CHECK (verdict IN ('run', 'review', 'ask', 'refuse')),
    decided_by TEXT NOT NULL CHECK (decided_by IN ('policy', 'reviewer', 'person')),
    risk TEXT NOT NULL DEFAULT '' CHECK (risk IN ('', 'low', 'medium', 'high')),
    reason TEXT NOT NULL,
    model TEXT NOT NULL DEFAULT '',
    summary TEXT NOT NULL,
    created_at INTEGER NOT NULL
);
CREATE INDEX idx_action_decisions_history ON action_decisions(instance_id, created_at, id);
CREATE INDEX idx_action_decisions_session ON action_decisions(session_id, created_at, id);

CREATE TABLE request_reminders (
    profile_id TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
    request_kind TEXT NOT NULL,
    session_id TEXT NOT NULL DEFAULT '',
    workspace_id TEXT NOT NULL DEFAULT '',
    ended_at INTEGER,
    request_id TEXT NOT NULL,
    step INTEGER NOT NULL CHECK (step IN (0, 1, 2)),
    due_at INTEGER NOT NULL,
    event_id TEXT NOT NULL DEFAULT '',
    delivery_request_id TEXT NOT NULL DEFAULT '',
    claimed_at INTEGER,
    silent INTEGER NOT NULL DEFAULT 0 CHECK (silent IN (0, 1)),
    state TEXT NOT NULL DEFAULT 'waiting' CHECK (state IN ('waiting', 'sending', 'sent', 'canceled')),
    PRIMARY KEY (request_kind, request_id, step)
);
CREATE INDEX idx_request_reminders_due ON request_reminders(state, due_at);
CREATE INDEX idx_request_reminders_profile ON request_reminders(profile_id);
CREATE INDEX idx_request_reminders_session ON request_reminders(session_id) WHERE ended_at IS NULL;
CREATE INDEX idx_request_reminders_end ON request_reminders(ended_at) WHERE ended_at IS NOT NULL;
CREATE INDEX idx_request_reminders_event ON request_reminders(event_id) WHERE state='sending';
CREATE INDEX idx_request_reminders_group ON request_reminders(event_id) WHERE delivery_request_id<>'';

CREATE TABLE agent_follow_ups (
    id TEXT NOT NULL PRIMARY KEY,
    instance_id TEXT NOT NULL REFERENCES agent_instances(id) ON DELETE CASCADE,
    origin TEXT NOT NULL CHECK (origin IN ('conversation', 'manual')),
    kind TEXT NOT NULL CHECK (kind IN ('commitment', 'reply')),
    owner TEXT NOT NULL CHECK (owner IN ('agent', 'person', 'third_party')),
    title TEXT NOT NULL,
    quote TEXT,
    quote_digest TEXT,
    due_at INTEGER,
    due_date_only INTEGER NOT NULL DEFAULT 0 CHECK (due_date_only IN (0, 1)),
    timezone TEXT NOT NULL DEFAULT '',
    person TEXT NOT NULL DEFAULT '',
    subject TEXT NOT NULL DEFAULT '',
    source_tool TEXT NOT NULL DEFAULT '',
    source_account TEXT NOT NULL DEFAULT '',
    source_ref TEXT NOT NULL DEFAULT '',
    source_session_id TEXT,
    source_turn_id TEXT,
    evidence_after INTEGER,
    source_anchor TEXT NOT NULL DEFAULT '',
    state TEXT NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'snoozed', 'done', 'dismissed')),
    snoozed_until INTEGER,
    deadline_generation INTEGER NOT NULL DEFAULT 1,
    nudged_generation INTEGER NOT NULL DEFAULT 0,
    last_check_at INTEGER,
    last_check_error TEXT NOT NULL DEFAULT '',
    closed_reason TEXT NOT NULL DEFAULT '',
    closed_at INTEGER,
    expects TEXT NOT NULL DEFAULT 'reply' CHECK (expects IN ('reply', 'approval', 'item')),
    answer_message_id TEXT NOT NULL DEFAULT '',
    answer_text TEXT NOT NULL DEFAULT '',
    answer_at INTEGER,
    answer_verdict TEXT NOT NULL DEFAULT '',
    name_required_until INTEGER,
    CHECK ((origin = 'manual' AND quote IS NULL AND quote_digest IS NULL)
        OR (origin = 'conversation' AND quote IS NOT NULL AND quote <> ''
            AND quote_digest IS NOT NULL AND quote_digest <> ''
            AND source_session_id IS NOT NULL AND source_session_id <> ''
            AND source_turn_id IS NOT NULL AND source_turn_id <> ''))
);
CREATE UNIQUE INDEX idx_agent_follow_ups_source
    ON agent_follow_ups(source_session_id, source_turn_id, quote_digest) WHERE origin = 'conversation';
CREATE INDEX idx_agent_follow_ups_due ON agent_follow_ups(instance_id, state, due_at);

CREATE TABLE agent_proposal_outcomes (
    report_id TEXT NOT NULL,
    proposal_index INTEGER NOT NULL CHECK (proposal_index >= 0),
    instance_id TEXT NOT NULL REFERENCES agent_instances(id) ON DELETE CASCADE,
    kind TEXT NOT NULL,
    outcome TEXT NOT NULL CHECK (outcome IN ('seen', 'picked', 'dismissed', 'snoozed')),
    at INTEGER NOT NULL,
    PRIMARY KEY (report_id, proposal_index, outcome, at)
);
CREATE INDEX idx_agent_proposal_outcomes_history ON agent_proposal_outcomes(instance_id, kind, at);

CREATE TABLE agent_proposal_kinds (
    instance_id TEXT NOT NULL REFERENCES agent_instances(id) ON DELETE CASCADE,
    kind TEXT NOT NULL,
    held_until INTEGER,
    released_at INTEGER,
    updated_at INTEGER NOT NULL,
    PRIMARY KEY (instance_id, kind)
);

CREATE TABLE suspicious_content (
    id TEXT NOT NULL PRIMARY KEY,
    instance_id TEXT NOT NULL REFERENCES agent_instances(id) ON DELETE CASCADE,
    session_id TEXT,
    turn_id TEXT,
    source TEXT NOT NULL,
    source_ref TEXT NOT NULL,
    rule TEXT NOT NULL,
    content_redacted TEXT NOT NULL CHECK (length(CAST(content_redacted AS BLOB)) <= 8192),
    content_digest TEXT NOT NULL,
    state TEXT NOT NULL DEFAULT 'held' CHECK (state IN ('held', 'released', 'dismissed')),
    created_at INTEGER NOT NULL,
    cleared_at INTEGER
);
CREATE INDEX idx_suspicious_content_history ON suspicious_content(instance_id, state, created_at);
CREATE INDEX idx_suspicious_content_session ON suspicious_content(session_id) WHERE cleared_at IS NULL;

CREATE TABLE external_operations (
    id TEXT NOT NULL PRIMARY KEY,
    session_id TEXT NOT NULL,
    instance_id TEXT NOT NULL REFERENCES agent_instances(id) ON DELETE CASCADE,
    tool_id TEXT NOT NULL,
    account TEXT NOT NULL DEFAULT '',
    effect_digest TEXT NOT NULL,
    request_key TEXT NOT NULL UNIQUE,
    approval_id TEXT,
    state TEXT NOT NULL CHECK (state IN ('prepared', 'sent', 'confirmed', 'failed', 'uncertain', 'resolved')),
    receipt_json TEXT CHECK (receipt_json IS NULL OR json_valid(receipt_json)),
    created_at INTEGER NOT NULL,
    sent_at INTEGER,
    finished_at INTEGER
);
CREATE UNIQUE INDEX idx_external_operations_active_effect
    ON external_operations(effect_digest) WHERE state IN ('sent', 'uncertain');
CREATE INDEX idx_external_operations_history ON external_operations(instance_id, state, created_at);

CREATE TABLE turn_checks (
    origin_session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    request_id TEXT NOT NULL,
    state TEXT NOT NULL CHECK (state IN (
        'checking', 'due', 'queued', 'unchecked', 'blocked', 'waiting', 'done', 'needs_you', 'superseded'
    )),
    correction_session_id TEXT REFERENCES sessions(id) ON DELETE SET NULL,
    correction_message_id TEXT NOT NULL DEFAULT '',
    checked_turn_id TEXT NOT NULL,
    published_at INTEGER NOT NULL DEFAULT 0,
    updated_at INTEGER NOT NULL,
    gap TEXT NOT NULL DEFAULT '',
    next_action TEXT NOT NULL DEFAULT '',
    evidence_json TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(evidence_json)),
    PRIMARY KEY (origin_session_id, request_id)
);

CREATE TABLE monthly_budget_state (
    profile_id TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
    scope TEXT NOT NULL,
    month TEXT NOT NULL,
    notified_80_at INTEGER,
    paused_at INTEGER,
    resumed_at INTEGER,
    global_resumed_at INTEGER,
    PRIMARY KEY (profile_id, scope, month)
);

CREATE TABLE agent_always_ask (
    instance_id TEXT NOT NULL REFERENCES agent_instances(id) ON DELETE CASCADE,
    subject TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    PRIMARY KEY (instance_id, subject)
);

CREATE TABLE agent_memory_origins (
    profile_id TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
    origin TEXT NOT NULL,
    agent_name TEXT NOT NULL,
    entry_digest TEXT NOT NULL,
    session_id TEXT NOT NULL,
    turn_id TEXT NOT NULL,
    quote TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    pending_replace TEXT,
    PRIMARY KEY (profile_id, origin, agent_name, entry_digest)
);

CREATE TABLE agent_memory_removed (
    profile_id TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
    origin TEXT NOT NULL,
    agent_name TEXT NOT NULL,
    entry_digest TEXT NOT NULL,
    session_id TEXT NOT NULL,
    turn_id TEXT NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('intent', 'applied')),
    target_digest TEXT NOT NULL DEFAULT '',
    removed_at INTEGER NOT NULL,
    PRIMARY KEY (profile_id, origin, agent_name, entry_digest, session_id, turn_id)
);
