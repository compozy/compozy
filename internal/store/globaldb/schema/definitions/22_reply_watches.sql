CREATE TABLE session_prompt_reply_watches (
    id TEXT PRIMARY KEY NOT NULL,
    workspace_id TEXT NOT NULL,
    sender_session_id TEXT NOT NULL,
    target_workspace_id TEXT NOT NULL,
    target_session_id TEXT NOT NULL,
    message_id TEXT NOT NULL,
    admission_id TEXT NOT NULL,
    turn_id TEXT,
    queue_entry_id TEXT,
    delivered_input_id TEXT,
    abandon_reason TEXT CHECK (abandon_reason IN ('sender_gone', 'send_failed', 'superseded')),
    hop INTEGER NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('armed', 'fired', 'delivered', 'abandoned')),
    outcome TEXT CHECK (outcome IN ('completed', 'failed', 'canceled', 'dropped', 'unknown', 'expired')),
    reply_text TEXT,
    reply_truncated INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL,
    fired_at TEXT,
    delivered_at TEXT,
    follow_up_after INTEGER NOT NULL DEFAULT 0,
    interim_wait TEXT,
    role TEXT NOT NULL DEFAULT 'local' CHECK (role IN ('local', 'remote')),
    sender_key TEXT NOT NULL DEFAULT '',
    last_revision INTEGER NOT NULL DEFAULT 0,
    request_id TEXT NOT NULL DEFAULT '',
    from_workspace_id TEXT NOT NULL DEFAULT '',
    from_profile_id TEXT NOT NULL DEFAULT '',
    from_agent_name TEXT NOT NULL DEFAULT '',
    from_title TEXT NOT NULL DEFAULT '',
    interactions_json TEXT NOT NULL DEFAULT '[]',
    UNIQUE (target_session_id, message_id)
);
CREATE UNIQUE INDEX uq_reply_watches_request ON session_prompt_reply_watches(sender_key, request_id) WHERE request_id <> '';
CREATE INDEX idx_reply_watches_sender_state ON session_prompt_reply_watches(sender_session_id, state);
CREATE INDEX idx_reply_watches_target_turn ON session_prompt_reply_watches(target_session_id, turn_id);
CREATE INDEX idx_reply_watches_target_queue ON session_prompt_reply_watches(target_session_id, queue_entry_id);
CREATE INDEX idx_reply_watches_pending ON session_prompt_reply_watches(created_at, id) WHERE state IN ('armed', 'fired');
CREATE INDEX idx_reply_watches_target_pending ON session_prompt_reply_watches(target_session_id, created_at, id) WHERE state IN ('armed', 'fired');
CREATE INDEX idx_reply_watches_rearm ON session_prompt_reply_watches(admission_id) WHERE state = 'abandoned' AND abandon_reason = 'send_failed';

CREATE TABLE session_reply_markers (
    watch_id TEXT NOT NULL,
    turn_id TEXT NOT NULL,
    target_session_id TEXT NOT NULL,
    fired_at TEXT NOT NULL,
    content TEXT NOT NULL,
    PRIMARY KEY (watch_id, turn_id)
);
