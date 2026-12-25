-- Tombstones preserve logical deletion across the independent telemetry WAL.
CREATE TABLE telemetry_deleted_scopes (
    kind TEXT NOT NULL CHECK (kind IN ('profile', 'workspace')),
    scope_id TEXT NOT NULL,
    PRIMARY KEY (kind, scope_id)
);

CREATE TRIGGER telemetry_profile_deleted AFTER DELETE ON profiles BEGIN
    INSERT OR IGNORE INTO telemetry_deleted_scopes(kind, scope_id) VALUES ('profile', OLD.id);
END;

-- A completed marker rejects a late agent write after its session left the catalog.
CREATE TABLE telemetry_deleted_sessions (
    session_id TEXT NOT NULL PRIMARY KEY,
    pending INTEGER NOT NULL DEFAULT 1 CHECK (pending IN (0, 1))
);

CREATE INDEX idx_pending_session_telemetry ON telemetry_deleted_sessions(session_id) WHERE pending = 1;
