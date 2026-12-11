CREATE TABLE session_move_requests (
    request_id TEXT PRIMARY KEY NOT NULL,
    session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    computer_id TEXT NOT NULL DEFAULT '',
    continuation_prompt TEXT NOT NULL DEFAULT '',
    reason TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL CHECK (status IN ('pending','confirmed','dismissed','dismissed_by_input','superseded','moved','failed','expired')),
    superseded_by TEXT NOT NULL DEFAULT '',
    move_id TEXT NOT NULL DEFAULT '',
    error_code TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    resolved_at TEXT
);

CREATE UNIQUE INDEX idx_session_move_requests_open ON session_move_requests(session_id)
    WHERE status IN ('pending','confirmed');
CREATE INDEX idx_session_move_requests_session ON session_move_requests(session_id);
