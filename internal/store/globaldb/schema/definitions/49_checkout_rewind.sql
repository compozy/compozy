-- Recovery must survive removal of the session and its database.
-- Idempotency keys are session-scoped, as in the per-session rewind receipts.
CREATE TABLE checkout_rewind_recovery (
    idempotency_key      TEXT NOT NULL,
    session_id           TEXT NOT NULL,
    workspace_id         TEXT NOT NULL,
    profile              TEXT NOT NULL,
    request_hash         TEXT NOT NULL,
    checkout_root        TEXT NOT NULL,
    checkout_identity    TEXT NOT NULL DEFAULT '',
    source_message_id    TEXT NOT NULL DEFAULT '',
    created_directories_json TEXT NOT NULL DEFAULT '[]' CHECK(json_valid(created_directories_json)),
    baseline_tree_oid    TEXT NOT NULL,
    pre_restore_tree_oid TEXT NOT NULL,
    safety_ref           TEXT NOT NULL,
    planned_paths_json   TEXT NOT NULL DEFAULT '[]' CHECK(json_valid(planned_paths_json)),
    applied_paths_json   TEXT NOT NULL DEFAULT '[]' CHECK(json_valid(applied_paths_json)),
    pending_path         TEXT NOT NULL DEFAULT '',
    phase                TEXT NOT NULL
                         CHECK(phase IN ('prepared', 'files_restored', 'committed', 'rolled_back', 'recovery_incomplete')),
    last_error           TEXT NOT NULL DEFAULT '',
    release_pending      INTEGER NOT NULL DEFAULT 0 CHECK(release_pending IN (0, 1)),
    created_at           TEXT NOT NULL,
    updated_at           TEXT NOT NULL,
    PRIMARY KEY (session_id, idempotency_key)
);

CREATE INDEX idx_checkout_rewind_recovery_unresolved
    ON checkout_rewind_recovery(checkout_root)
    WHERE phase NOT IN ('committed', 'rolled_back');

CREATE TABLE session_checkout_activity (
    session_id           TEXT NOT NULL,
    checkout_root        TEXT NOT NULL,
    last_turn_at         TEXT NOT NULL,
    last_write_at        TEXT NOT NULL DEFAULT '',
    read_only_proven     INTEGER NOT NULL DEFAULT 0 CHECK(read_only_proven IN (0, 1)),
    PRIMARY KEY (session_id, checkout_root)
);

-- A late close can retire only its own admission, even after a daemon restart.
CREATE TABLE session_checkout_writers (
    writer_id            TEXT NOT NULL PRIMARY KEY,
    session_id           TEXT NOT NULL,
    checkout_root        TEXT NOT NULL
);

CREATE INDEX idx_session_checkout_writers_owner
    ON session_checkout_writers(session_id, checkout_root);
