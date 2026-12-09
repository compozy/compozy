CREATE TABLE session_move_routes (
    move_id TEXT PRIMARY KEY NOT NULL,
    protocol TEXT NOT NULL,
    source_computer_id TEXT NOT NULL,
    target_computer_id TEXT NOT NULL,
    source_session_id TEXT NOT NULL,
    request_fingerprint TEXT NOT NULL DEFAULT '',
    idempotency_key TEXT UNIQUE,
    adopted INTEGER NOT NULL DEFAULT 0 CHECK (adopted IN (0, 1)),
    phase TEXT NOT NULL,
    attempt INTEGER NOT NULL DEFAULT 0 CHECK (attempt BETWEEN 0 AND 3),
    next_attempt_at TEXT,
    attempts INTEGER NOT NULL DEFAULT 0,
    last_error TEXT NOT NULL DEFAULT '',
    checkpoint_json TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
