CREATE TABLE session_tool_grants (
    id TEXT PRIMARY KEY,
    session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    publisher TEXT NOT NULL,
    tool_pattern TEXT NOT NULL,
    source TEXT NOT NULL,
    receipt_id TEXT NOT NULL,
    created_at TEXT NOT NULL,
    revoked_at TEXT
);

CREATE UNIQUE INDEX idx_session_tool_grants_receipt
    ON session_tool_grants(session_id, publisher, tool_pattern, receipt_id);
