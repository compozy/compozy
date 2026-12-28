-- +goose Up
ALTER TABLE members ADD COLUMN restarts INTEGER NOT NULL DEFAULT 0;

CREATE TABLE member_restarts (
    id INTEGER PRIMARY KEY,
    swarm_id TEXT NOT NULL,
    member_name TEXT NOT NULL,
    requested_by TEXT NOT NULL,
    request_id TEXT NOT NULL,
    request_json TEXT NOT NULL,
    runtime_json TEXT NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('running', 'done', 'failed')),
    step INTEGER NOT NULL CHECK (step BETWEEN 1 AND 6),
    epoch INTEGER NOT NULL,
    started_ms INTEGER NOT NULL,
    child_name TEXT NOT NULL,
    session_id TEXT,
    child_archived INTEGER NOT NULL DEFAULT 0 CHECK (child_archived IN (0, 1)),
    previous_session_id TEXT NOT NULL,
    joined_at TEXT,
    left_at TEXT,
    usage_baseline_tokens INTEGER NOT NULL DEFAULT 0,
    usage_baseline_cost REAL,
    usage_baseline_currency TEXT NOT NULL DEFAULT '',
    events_cursor INTEGER NOT NULL DEFAULT 0,
    events_read INTEGER NOT NULL DEFAULT 0 CHECK (events_read IN (0, 1)),
    brief_seq INTEGER,
    prompt_text TEXT,
    checkout_json TEXT,
    delivery TEXT CHECK (delivery IN ('pending', 'sent', 'refused', 'canceled')),
    cleanup_reason TEXT,
    result_json TEXT,
    failure_code TEXT,
    FOREIGN KEY (swarm_id, member_name) REFERENCES members(swarm_id, name),
    UNIQUE (swarm_id, requested_by, request_id),
    UNIQUE (swarm_id, child_name)
);
CREATE UNIQUE INDEX member_restarts_running ON member_restarts(swarm_id, member_name)
    WHERE state = 'running';
CREATE INDEX member_restarts_previous ON member_restarts(previous_session_id) WHERE step >= 4;

CREATE VIEW member_sessions AS
SELECT m.swarm_id, m.name, m.kind, m.session_id,
    CASE m.kind WHEN 'lead' THEN s.created_at ELSE f.time END AS joined_at,
    m.retired_at AS left_at, m.usage_baseline_tokens, m.usage_baseline_cost, m.usage_baseline_currency,
    1 AS current
FROM members m JOIN swarms s ON s.id = m.swarm_id
LEFT JOIN messages f ON f.swarm_id = m.swarm_id AND f.seq = m.brief_seq
WHERE m.session_id IS NOT NULL
UNION ALL
SELECT r.swarm_id, r.member_name, m.kind, r.previous_session_id, r.joined_at, r.left_at,
    r.usage_baseline_tokens, r.usage_baseline_cost, r.usage_baseline_currency, 0
FROM member_restarts r JOIN members m ON m.swarm_id = r.swarm_id AND m.name = r.member_name
WHERE r.step >= 4;

-- +goose Down
DROP VIEW member_sessions;
DROP TABLE member_restarts;
ALTER TABLE members DROP COLUMN restarts;
