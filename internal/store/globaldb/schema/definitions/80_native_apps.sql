CREATE TABLE native_app_grants (
    profile_id TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
    workspace_id TEXT NOT NULL,
    agent_name TEXT NOT NULL CHECK (trim(agent_name) <> ''),
    platform TEXT NOT NULL,
    app_id TEXT NOT NULL,
    display_name TEXT NOT NULL,
    access TEXT NOT NULL CHECK (access IN ('read', 'control')),
    created_at INTEGER NOT NULL,
    PRIMARY KEY (profile_id, workspace_id, agent_name, platform, app_id)
);

CREATE TABLE native_app_stops (
    session_id TEXT NOT NULL PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE
);
