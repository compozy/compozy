-- A receipt must survive removal of an import. Do not reference agent_instances.
CREATE TABLE agent_instance_moves (
    move_id TEXT PRIMARY KEY NOT NULL,
    role TEXT NOT NULL CHECK (role IN ('source', 'target')),
    instance_id TEXT NOT NULL,
    profile_id TEXT NOT NULL,
    workspace_id TEXT NOT NULL,
    phase TEXT NOT NULL,
    generation INTEGER NOT NULL CHECK (generation > 0),
    attempt INTEGER NOT NULL DEFAULT 1,
    deadline INTEGER NOT NULL,
    source_computer_id TEXT NOT NULL,
    target_computer_id TEXT NOT NULL,
    payload_digest TEXT NOT NULL DEFAULT '',
    decision_token TEXT NOT NULL,
    previous_state_json TEXT NOT NULL DEFAULT '{}',
    held_automation_json TEXT NOT NULL DEFAULT '{}',
    receipts_json TEXT NOT NULL DEFAULT '{}',
    missing_json TEXT NOT NULL DEFAULT '[]',
    error_code TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE UNIQUE INDEX idx_agent_moves_pending ON agent_instance_moves(instance_id)
    WHERE phase NOT IN ('completed', 'failed', 'canceled', 'superseded');
CREATE INDEX idx_agent_moves_history ON agent_instance_moves(instance_id, created_at DESC);
