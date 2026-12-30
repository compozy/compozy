-- The queue stores transcript references only. A receipt prevents a duplicate turn
-- notification from scheduling another model call after a restart.
CREATE TABLE agent_extraction_turns (
    seq INTEGER PRIMARY KEY AUTOINCREMENT,
    instance_id TEXT NOT NULL REFERENCES agent_instances(id) ON DELETE CASCADE,
    extractor TEXT NOT NULL CHECK (extractor IN ('memory', 'follow_up')),
    session_id TEXT NOT NULL,
    turn_id TEXT NOT NULL,
    turn_at INTEGER NOT NULL,
    profile_id TEXT NOT NULL,
    origin TEXT NOT NULL,
    agent_name TEXT NOT NULL,
    attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    transient_failures INTEGER NOT NULL DEFAULT 0 CHECK (transient_failures >= 0),
    next_attempt_at INTEGER NOT NULL DEFAULT 0,
    state TEXT NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'complete', 'failed')),
    UNIQUE (instance_id, extractor, session_id, turn_id)
);
CREATE INDEX idx_agent_extraction_pending ON agent_extraction_turns(instance_id, extractor, seq)
    WHERE state = 'pending';

CREATE TABLE agent_extraction_cursors (
    instance_id TEXT NOT NULL REFERENCES agent_instances(id) ON DELETE CASCADE,
    extractor TEXT NOT NULL CHECK (extractor IN ('memory', 'follow_up')),
    last_seq INTEGER NOT NULL,
    session_id TEXT NOT NULL,
    turn_id TEXT NOT NULL,
    PRIMARY KEY (instance_id, extractor)
);
