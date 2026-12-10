-- +goose Up
CREATE TABLE swarms (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    lead_session_id TEXT NOT NULL,
    objective TEXT NOT NULL,
    title TEXT NOT NULL,
    objective_line TEXT NOT NULL DEFAULT '',
    state TEXT NOT NULL CHECK (state IN ('starting', 'open', 'paused', 'finished')),
    epoch INTEGER NOT NULL DEFAULT 0,
    request_id TEXT NOT NULL,
    expected_annotation_key TEXT,
    pause_cause TEXT,
    stalled_since TEXT,
    last_stall_notice_at TEXT,
    limit_live_members INTEGER NOT NULL CHECK (limit_live_members BETWEEN 1 AND 64),
    limit_spend_tokens INTEGER CHECK (limit_spend_tokens > 0),
    helpers_enabled INTEGER NOT NULL,
    stall_minutes INTEGER NOT NULL CHECK (stall_minutes BETWEEN 1 AND 60),
    final_summary TEXT,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    finished_at TEXT,
    UNIQUE (lead_session_id, request_id)
);
CREATE UNIQUE INDEX swarms_current_lead ON swarms (lead_session_id) WHERE state <> 'finished';

CREATE TABLE groups (
    swarm_id TEXT NOT NULL REFERENCES swarms(id),
    name TEXT NOT NULL,
    title TEXT NOT NULL,
    position INTEGER NOT NULL,
    PRIMARY KEY (swarm_id, name)
);

CREATE TABLE members (
    swarm_id TEXT NOT NULL REFERENCES swarms(id),
    name TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('lead', 'member', 'helper')),
    added_by TEXT,
    session_id TEXT,
    state TEXT NOT NULL CHECK (state IN ('adding', 'live', 'retiring', 'retired', 'add_failed')),
    add_step INTEGER NOT NULL DEFAULT 0,
    request_id TEXT,
    request_json TEXT,
    epoch INTEGER NOT NULL DEFAULT 0,
    group_name TEXT NOT NULL DEFAULT '',
    assignment_title TEXT NOT NULL DEFAULT '',
    assignment_state TEXT NOT NULL DEFAULT 'open' CHECK (assignment_state IN ('open', 'finished')),
    brief_seq INTEGER,
    workspace_mode TEXT,
    worktree_id TEXT,
    worktree_path TEXT,
    branch TEXT,
    base_commit TEXT,
    worktree_kept_reason TEXT,
    uncommitted_in_caller INTEGER NOT NULL DEFAULT 0,
    grant_result TEXT NOT NULL DEFAULT 'skipped',
    runtime_json TEXT,
    read_seq INTEGER NOT NULL DEFAULT 0,
    outstanding_wake_id INTEGER,
    activity TEXT NOT NULL DEFAULT 'idle',
    pending_questions INTEGER NOT NULL DEFAULT 0,
    pending_approvals INTEGER NOT NULL DEFAULT 0,
    last_provider_error TEXT,
    operator_stopped INTEGER NOT NULL DEFAULT 0,
    last_stop_seq INTEGER NOT NULL DEFAULT 0,
    events_cursor INTEGER NOT NULL DEFAULT 0,
    retired_at TEXT,
    done_summary_seq INTEGER,
    PRIMARY KEY (swarm_id, name),
    UNIQUE (swarm_id, added_by, request_id)
);
CREATE INDEX members_session ON members(session_id);

CREATE TABLE messages (
    swarm_id TEXT NOT NULL REFERENCES swarms(id),
    seq INTEGER NOT NULL,
    time TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    author_name TEXT NOT NULL,
    author_kind TEXT NOT NULL,
    kind TEXT NOT NULL,
    text TEXT NOT NULL,
    mentions_json TEXT NOT NULL DEFAULT '[]',
    cites_json TEXT NOT NULL DEFAULT '[]',
    request_id TEXT,
    PRIMARY KEY (swarm_id, seq),
    UNIQUE (swarm_id, author_name, request_id)
);
CREATE INDEX messages_author ON messages (swarm_id, author_name, seq);
CREATE INDEX messages_kind ON messages (swarm_id, kind, seq);

CREATE TABLE outbox (
    id INTEGER PRIMARY KEY,
    swarm_id TEXT NOT NULL REFERENCES swarms(id),
    target_name TEXT NOT NULL,
    first_unread_seq INTEGER NOT NULL,
    reason TEXT NOT NULL CHECK (reason IN ('mention', 'report', 'first_prompt', 'notice')),
    origin TEXT NOT NULL CHECK (origin IN ('invocation', 'extension')),
    state TEXT NOT NULL CHECK (state IN ('pending', 'held', 'sending', 'admitted', 'consumed', 'refused', 'lost', 'canceled')),
    attempt INTEGER NOT NULL DEFAULT 0,
    send_epoch INTEGER NOT NULL DEFAULT 0,
    disposition TEXT,
    turn_id TEXT,
    queue_entry_id TEXT,
    last_error TEXT,
    idempotency_key TEXT NOT NULL UNIQUE,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    settled_at TEXT,
    FOREIGN KEY (swarm_id, target_name) REFERENCES members(swarm_id, name)
);
CREATE INDEX outbox_state ON outbox (state, created_at);

CREATE TABLE settings (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

-- +goose Down
DROP TABLE settings;
DROP TABLE outbox;
DROP TABLE messages;
DROP TABLE members;
DROP TABLE groups;
DROP TABLE swarms;
