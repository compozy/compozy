-- One row records that background maintenance finished the event database of a session, so a
-- restart does not open it again. A later storage format selects the older rows again.
CREATE TABLE session_storage_conversions (
    session_id TEXT PRIMARY KEY NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    format INTEGER NOT NULL CHECK (format > 0),
    outcome TEXT NOT NULL CHECK (outcome IN ('converted', 'failed')),
    finished_at TEXT NOT NULL
);
