-- +goose Up
ALTER TABLE messages ADD COLUMN post_receipt TEXT;
ALTER TABLE outbox ADD COLUMN notice_batched INTEGER NOT NULL DEFAULT 0;
CREATE TABLE post_rates (
    swarm_id TEXT NOT NULL REFERENCES swarms(id),
    author_name TEXT NOT NULL,
    available_ms INTEGER NOT NULL,
    updated_ms INTEGER NOT NULL,
    PRIMARY KEY (swarm_id, author_name)
);
CREATE TABLE wake_notices (
    swarm_id TEXT NOT NULL REFERENCES swarms(id),
    first_id INTEGER NOT NULL REFERENCES outbox(id),
    message TEXT NOT NULL,
    last_attempt_ms INTEGER NOT NULL,
    sent INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (swarm_id, first_id)
);
CREATE INDEX pending_wake_notice ON wake_notices (swarm_id) WHERE sent = 0;
CREATE INDEX last_wake_notice ON wake_notices (swarm_id, last_attempt_ms);
CREATE INDEX outbox_swarm_status ON outbox (swarm_id, state, id);

-- +goose Down
DROP INDEX outbox_swarm_status;
DROP TABLE wake_notices;
DROP TABLE post_rates;
ALTER TABLE outbox DROP COLUMN notice_batched;
ALTER TABLE messages DROP COLUMN post_receipt;
