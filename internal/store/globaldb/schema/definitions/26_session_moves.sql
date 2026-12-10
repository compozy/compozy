-- Durable source and target journals survive deletion of the local session.
CREATE TABLE session_moves (
    move_id TEXT PRIMARY KEY NOT NULL,
    role TEXT NOT NULL,
    session_id TEXT NOT NULL DEFAULT '',
    workspace_id TEXT NOT NULL DEFAULT '',
    profile_id TEXT NOT NULL DEFAULT '',
    protocol TEXT NOT NULL,
    phase TEXT NOT NULL,
    pending_reason TEXT NOT NULL DEFAULT '' CHECK (pending_reason IN ('', 'turn', 'writers_changed')),
    phase_entered_at TEXT NOT NULL,
    deadline_at TEXT,
    setup_allowance_ms INTEGER NOT NULL DEFAULT 0,
    setup_started_at TEXT,
    attempt INTEGER NOT NULL DEFAULT 0 CHECK (attempt BETWEEN 0 AND 3),
    prepare_step TEXT NOT NULL DEFAULT '' CHECK (prepare_step IN ('', 'verifying', 'importing', 'restoring', 'restored', 'setup_running', 'setup_done')),
    writers_revision INTEGER NOT NULL DEFAULT 0,
    admitted_json TEXT NOT NULL DEFAULT '',
    grant_json TEXT NOT NULL DEFAULT '',
    runtime_resume TEXT NOT NULL DEFAULT '' CHECK (runtime_resume IN ('', 'pending', 'resumed', 'failed', 'not_needed')),
    controller_computer_id TEXT NOT NULL DEFAULT '',
    controller_seen_at TEXT,
    generation INTEGER NOT NULL DEFAULT 1 CHECK (generation > 0),
    chain_root_computer_id TEXT NOT NULL DEFAULT '',
    chain_root_session_id TEXT NOT NULL DEFAULT '',
    source_computer_id TEXT NOT NULL DEFAULT '',
    source_computer_name TEXT NOT NULL DEFAULT '',
    source_session_id TEXT NOT NULL DEFAULT '',
    target_computer_id TEXT NOT NULL DEFAULT '',
    target_computer_name TEXT NOT NULL DEFAULT '',
    target_session_id TEXT NOT NULL DEFAULT '',
    request_fingerprint TEXT NOT NULL DEFAULT '',
    payload_digest TEXT NOT NULL DEFAULT '',
    source_signing_kid TEXT NOT NULL DEFAULT '',
    source_signing_jwk TEXT NOT NULL DEFAULT '',
    decision_token TEXT NOT NULL DEFAULT '',
    snapshot_json TEXT NOT NULL DEFAULT '',
    writers_json TEXT NOT NULL DEFAULT '',
    monitors_json TEXT NOT NULL DEFAULT '',
    owned_resources_json TEXT NOT NULL DEFAULT '',
    prepared_receipt_json TEXT NOT NULL DEFAULT '',
    activation_receipt_json TEXT NOT NULL DEFAULT '',
    worktree_disposition TEXT NOT NULL DEFAULT '',
    worktree_reason TEXT NOT NULL DEFAULT '',
    bundle_path TEXT NOT NULL DEFAULT '',
    retained_until TEXT,
    error_code TEXT NOT NULL DEFAULT '',
    error_message TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    CHECK ((role = 'source' AND phase IN ('pending','freezing','exporting','committed','moved','aborted'))
        OR (role = 'target' AND phase IN ('preparing','prepared','active','aborted','abort_unverified')))
);

CREATE UNIQUE INDEX idx_session_moves_open ON session_moves(session_id, role)
    WHERE session_id <> '' AND phase NOT IN ('moved','active','aborted','abort_unverified');
CREATE INDEX idx_session_moves_phase ON session_moves(phase);
CREATE INDEX idx_session_moves_session_latest ON session_moves(session_id, created_at DESC, move_id DESC)
    WHERE session_id <> '';
