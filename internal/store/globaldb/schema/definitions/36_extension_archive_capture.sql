CREATE TABLE extension_archive_capture_failures (
    session_id TEXT NOT NULL PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE
);
