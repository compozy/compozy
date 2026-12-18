CREATE UNIQUE INDEX idx_sessions_label_scope ON sessions(profile_id, workspace_id, id);

CREATE TABLE session_label_catalogs (
 profile_id TEXT PRIMARY KEY REFERENCES profiles(id) ON DELETE CASCADE,
 revision INTEGER NOT NULL CHECK (revision >= 0)
);

CREATE TABLE session_label_groups (
 id TEXT PRIMARY KEY,
 profile_id TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
 name TEXT NOT NULL,
 name_key TEXT NOT NULL,
 mode TEXT NOT NULL CHECK (mode IN ('single', 'multiple')),
 position INTEGER NOT NULL CHECK (position >= 0),
 UNIQUE (profile_id, id),
 UNIQUE (profile_id, name_key)
);

CREATE TABLE session_labels (
 id TEXT PRIMARY KEY,
 profile_id TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
 group_id TEXT,
 name TEXT NOT NULL,
 name_key TEXT NOT NULL,
 color TEXT NOT NULL,
 position INTEGER NOT NULL CHECK (position >= 0),
 archived_at TEXT,
 UNIQUE (profile_id, id),
 FOREIGN KEY (profile_id, group_id) REFERENCES session_label_groups(profile_id, id)
);

CREATE UNIQUE INDEX idx_session_labels_active_name ON session_labels(profile_id, name_key) WHERE archived_at IS NULL;
CREATE INDEX idx_session_labels_order ON session_labels(profile_id, group_id, archived_at, position, id);
CREATE INDEX idx_session_labels_archive ON session_labels(profile_id, id) WHERE archived_at IS NOT NULL;

CREATE TABLE session_label_state (
 session_id TEXT PRIMARY KEY,
 profile_id TEXT NOT NULL,
 workspace_id TEXT NOT NULL,
 revision INTEGER NOT NULL CHECK (revision >= 0),
 UNIQUE (profile_id, session_id),
 FOREIGN KEY (profile_id, workspace_id, session_id) REFERENCES sessions(profile_id, workspace_id, id) ON DELETE CASCADE
);

CREATE TABLE session_label_assignments (
 profile_id TEXT NOT NULL,
 session_id TEXT NOT NULL,
 label_id TEXT NOT NULL,
 PRIMARY KEY (session_id, label_id),
 FOREIGN KEY (profile_id, session_id) REFERENCES session_label_state(profile_id, session_id) ON UPDATE CASCADE ON DELETE CASCADE,
 FOREIGN KEY (profile_id, label_id) REFERENCES session_labels(profile_id, id) ON DELETE CASCADE
);

CREATE INDEX idx_session_label_assignments ON session_label_assignments(profile_id, label_id, session_id);

CREATE TABLE session_label_detached_values (
 profile_id TEXT NOT NULL,
 session_id TEXT NOT NULL,
 label_id TEXT NOT NULL,
 PRIMARY KEY (session_id, label_id),
 FOREIGN KEY (profile_id, session_id) REFERENCES session_label_state(profile_id, session_id) ON UPDATE CASCADE ON DELETE CASCADE,
 FOREIGN KEY (profile_id, label_id) REFERENCES session_labels(profile_id, id) ON DELETE CASCADE
);

CREATE INDEX idx_session_label_detached_values ON session_label_detached_values(profile_id, label_id, session_id);
