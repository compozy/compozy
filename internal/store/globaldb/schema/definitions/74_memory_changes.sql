CREATE TABLE agent_memory_changes (
    seq INTEGER PRIMARY KEY AUTOINCREMENT,
    profile_id TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
    origin TEXT NOT NULL,
    agent_name TEXT NOT NULL,
    change_id TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    author TEXT NOT NULL CHECK (author IN ('operator','agent','daemon')),
    kind TEXT NOT NULL CHECK (kind IN ('add','edit','remove','merge','archive','rollback','undo')),
    state TEXT NOT NULL CHECK (state IN ('staged','applied')),
    undo_of TEXT NOT NULL DEFAULT '',
    undone INTEGER NOT NULL DEFAULT 0,
    lines_json TEXT NOT NULL CHECK (json_valid(lines_json)),
    archive_json TEXT NOT NULL CHECK (json_valid(archive_json)),
    sources_json TEXT NOT NULL CHECK (json_valid(sources_json)),
    UNIQUE (profile_id, origin, agent_name, change_id)
);

CREATE INDEX idx_agent_memory_changes_scope ON agent_memory_changes(profile_id, origin, agent_name, state, seq);
CREATE UNIQUE INDEX idx_agent_memory_staged ON agent_memory_changes(profile_id, origin, agent_name) WHERE state = 'staged';

CREATE TABLE agent_memory_extra_sources (
    profile_id TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
    origin TEXT NOT NULL,
    agent_name TEXT NOT NULL,
    entry_digest TEXT NOT NULL,
    position INTEGER NOT NULL,
    import_id TEXT NOT NULL DEFAULT '',
    session_id TEXT NOT NULL,
    turn_id TEXT NOT NULL,
    quote TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    PRIMARY KEY (profile_id, origin, agent_name, entry_digest, position)
);

CREATE TABLE agent_memory_tidy (
    profile_id TEXT NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
    origin TEXT NOT NULL,
    agent_name TEXT NOT NULL,
    digest TEXT NOT NULL,
    last_run INTEGER NOT NULL,
    PRIMARY KEY (profile_id, origin, agent_name)
);
