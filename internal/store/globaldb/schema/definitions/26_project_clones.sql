CREATE TABLE project_clones (
    repository_key TEXT PRIMARY KEY NOT NULL,
    clone_id TEXT NOT NULL UNIQUE,
    staging_path TEXT NOT NULL,
    final_path TEXT NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('cloning', 'complete')),
    updated_at TEXT NOT NULL
);
