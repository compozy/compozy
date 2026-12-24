-- +goose Up
CREATE TABLE lead_facts (
    lead_session_id TEXT PRIMARY KEY,
    swarm_id TEXT NOT NULL UNIQUE REFERENCES swarms(id) ON DELETE CASCADE,
    outcome TEXT CHECK (outcome IS NULL OR outcome IN ('delivered', 'partly', 'cancelled', 'finished')),
    open_left INTEGER NOT NULL DEFAULT 0 CHECK (open_left >= 0),
    revision INTEGER NOT NULL CHECK (revision >= 1),
    published_revision INTEGER NOT NULL DEFAULT 0
);

INSERT INTO lead_facts (lead_session_id, swarm_id, outcome, open_left, revision, published_revision)
SELECT s.lead_session_id, s.id,
    CASE WHEN s.state = 'finished' THEN COALESCE(s.outcome, 'finished') END,
    (SELECT COUNT(*) FROM swarm_left l WHERE l.swarm_id = s.id AND l.handled_at IS NULL AND s.state = 'finished'),
    1, 0
FROM swarms s
WHERE s.id = (
    SELECT newest.id FROM swarms newest WHERE newest.lead_session_id = s.lead_session_id AND newest.state <> 'starting'
    ORDER BY newest.state <> 'finished' DESC, newest.created_at DESC, newest.rowid DESC LIMIT 1
);

-- +goose Down
DROP TABLE lead_facts;
