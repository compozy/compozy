CREATE TABLE agent_deliveries (
    dedupe_key TEXT PRIMARY KEY NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('file','report','pull_request')),
    title TEXT NOT NULL,
    ref TEXT NOT NULL,
    digest TEXT NOT NULL DEFAULT '',
    file_size INTEGER NOT NULL DEFAULT 0,
    first_at TEXT NOT NULL,
    last_at TEXT NOT NULL
);

CREATE TABLE agent_delivery_sources (
    delivery_id TEXT NOT NULL REFERENCES agent_deliveries(dedupe_key) ON DELETE CASCADE,
    profile_id TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
    workspace_id TEXT REFERENCES workspaces(id) ON DELETE CASCADE,
    agent_name TEXT NOT NULL,
    source_agent TEXT NOT NULL,
    session_id TEXT NOT NULL,
    session_title TEXT NOT NULL DEFAULT '',
    turn_id TEXT NOT NULL DEFAULT '',
    title TEXT NOT NULL,
    proof TEXT NOT NULL CHECK (proof IN ('declared','proven')),
    forge_account TEXT NOT NULL DEFAULT '',
    repo_key TEXT NOT NULL DEFAULT '',
    branch TEXT NOT NULL DEFAULT '',
    pr_number INTEGER NOT NULL DEFAULT 0,
    checkout_root TEXT NOT NULL DEFAULT '',
    at TEXT NOT NULL,
    PRIMARY KEY (delivery_id, session_id, turn_id, repo_key, branch)
);
CREATE INDEX agent_delivery_scope ON agent_delivery_sources(profile_id, agent_name, workspace_id, at DESC);
CREATE INDEX agent_delivery_forge ON agent_delivery_sources(workspace_id,repo_key,branch,session_id);

CREATE TRIGGER agent_delivery_last_source AFTER DELETE ON agent_delivery_sources
WHEN NOT EXISTS (SELECT 1 FROM agent_delivery_sources WHERE delivery_id=OLD.delivery_id)
BEGIN
    DELETE FROM agent_deliveries WHERE dedupe_key=OLD.delivery_id;
END;

CREATE TRIGGER agent_delivery_session_cursor AFTER DELETE ON sessions
BEGIN
    DELETE FROM app_metadata WHERE key='agent_output.cursor.' || OLD.id;
END;
