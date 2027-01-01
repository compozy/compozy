CREATE TABLE first_task_runs (
    id TEXT PRIMARY KEY,
    profile_id TEXT NOT NULL REFERENCES profiles(id),
    workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    task_id TEXT NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('running', 'done', 'failed', 'interrupted', 'canceled')),
    provider TEXT NOT NULL,
    model TEXT NOT NULL,
    reads_json TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(reads_json) AND json_type(reads_json) = 'array'),
    result TEXT NOT NULL DEFAULT '' CHECK (length(CAST(result AS BLOB)) <= 65536),
    failure_code TEXT NOT NULL DEFAULT '',
    idempotency_key TEXT NOT NULL,
    created_at TEXT NOT NULL,
    finished_at TEXT,
    UNIQUE (profile_id, idempotency_key)
);
CREATE UNIQUE INDEX first_task_running_profile ON first_task_runs(profile_id) WHERE state = 'running';
