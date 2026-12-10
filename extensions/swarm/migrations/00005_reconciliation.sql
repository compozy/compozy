-- +goose Up
ALTER TABLE members ADD COLUMN add_started_ms INTEGER NOT NULL DEFAULT 0;
UPDATE members SET add_started_ms = CAST(unixepoch('subsec') * 1000 AS INTEGER) WHERE state = 'adding';
ALTER TABLE swarms ADD COLUMN quiet_since_ms INTEGER;
ALTER TABLE swarms ADD COLUMN wake_notice_due_ms INTEGER;
ALTER TABLE members ADD COLUMN latest_turn_id TEXT;

CREATE TABLE turn_spans (
    swarm_id TEXT NOT NULL,
    member_name TEXT NOT NULL,
    turn_id TEXT NOT NULL,
    started_at TEXT,
    ended_at TEXT,
    end_reason TEXT,
    provider_notice INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (swarm_id, member_name, turn_id),
    FOREIGN KEY (swarm_id, member_name) REFERENCES members(swarm_id, name)
);

CREATE TABLE provider_notice_events (
    swarm_id TEXT NOT NULL REFERENCES swarms(id),
    event_key TEXT NOT NULL,
    message TEXT NOT NULL,
    batched INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (swarm_id, event_key)
);
CREATE INDEX pending_provider_notice ON provider_notice_events (swarm_id) WHERE batched = 0;

CREATE TABLE provider_notice_batches (
    swarm_id TEXT NOT NULL REFERENCES swarms(id),
    first_id INTEGER NOT NULL,
    message TEXT NOT NULL,
    last_attempt_ms INTEGER NOT NULL,
    sent INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (swarm_id, first_id)
);
INSERT INTO provider_notice_batches SELECT swarm_id, first_id, message, last_attempt_ms, sent FROM wake_notices;

-- +goose Down
DROP TABLE provider_notice_batches;
DROP TABLE provider_notice_events;
DROP TABLE turn_spans;
ALTER TABLE members DROP COLUMN latest_turn_id;
ALTER TABLE swarms DROP COLUMN quiet_since_ms;
ALTER TABLE swarms DROP COLUMN wake_notice_due_ms;
ALTER TABLE members DROP COLUMN add_started_ms;
