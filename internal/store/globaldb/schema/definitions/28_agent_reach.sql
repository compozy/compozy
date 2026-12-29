CREATE TABLE remote_reply_outbox (
    watch_id TEXT NOT NULL,
    revision INTEGER NOT NULL CHECK (revision > 0),
    final INTEGER NOT NULL CHECK (final IN (0, 1)),
    interim INTEGER NOT NULL CHECK (interim IN (0, 1)),
    outcome TEXT NOT NULL,
    reply_text TEXT NOT NULL,
    reply_truncated INTEGER NOT NULL CHECK (reply_truncated IN (0, 1)),
    hop INTEGER NOT NULL,
    from_session_id TEXT NOT NULL,
    from_workspace_id TEXT NOT NULL,
    from_profile_id TEXT NOT NULL,
    from_agent_name TEXT NOT NULL,
    from_title TEXT NOT NULL,
    created_at TEXT NOT NULL,
    PRIMARY KEY (watch_id, revision)
);
CREATE INDEX idx_remote_reply_outbox_created ON remote_reply_outbox(created_at);

CREATE TABLE remote_reply_collectors (
    id TEXT PRIMARY KEY NOT NULL,
    sender_session_id TEXT NOT NULL,
    target_computer_id TEXT NOT NULL,
    target_address TEXT NOT NULL,
    target_session_id TEXT NOT NULL DEFAULT '',
    message_id TEXT NOT NULL,
    remote_watch_id TEXT NOT NULL DEFAULT '',
    hop INTEGER NOT NULL,
    sent_as TEXT NOT NULL CHECK (sent_as IN ('computer', 'device')),
    state TEXT NOT NULL DEFAULT 'sending' CHECK (state IN ('sending', 'waiting', 'closing')),
    last_revision INTEGER NOT NULL DEFAULT 0 CHECK (last_revision >= 0),
    created_at TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    UNIQUE (sender_session_id, sent_as, target_computer_id, target_address, message_id)
);
CREATE INDEX idx_remote_reply_collectors_route ON remote_reply_collectors(target_computer_id, sent_as, state, id);

CREATE TABLE remote_reply_attempts (
    collector_id TEXT NOT NULL REFERENCES remote_reply_collectors(id) ON DELETE CASCADE,
    hop INTEGER NOT NULL,
    attempts INTEGER NOT NULL CHECK (attempts >= 0),
    last_attempt_at TEXT NOT NULL,
    PRIMARY KEY (collector_id, hop)
);

CREATE TABLE session_message_receipts (
    seq INTEGER PRIMARY KEY AUTOINCREMENT,
    item_id TEXT NOT NULL UNIQUE,
    kind TEXT NOT NULL CHECK (kind IN ('message', 'answer', 'file')),
    created_at TEXT NOT NULL,
    receiver_session_id TEXT NOT NULL,
    receiver_workspace_id TEXT NOT NULL,
    sender_kind TEXT NOT NULL,
    sender_key TEXT NOT NULL,
    sender_computer_id TEXT NOT NULL DEFAULT '',
    sender_computer_name TEXT NOT NULL DEFAULT '',
    sender_session_id TEXT NOT NULL DEFAULT '',
    sender_workspace_id TEXT NOT NULL DEFAULT '',
    sender_profile_id TEXT NOT NULL DEFAULT '',
    sender_title TEXT NOT NULL DEFAULT '',
    sender_agent_name TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_session_message_receipts_created ON session_message_receipts(created_at);
