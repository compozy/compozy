-- +goose Up
ALTER TABLE members ADD COLUMN pending_credentials INTEGER NOT NULL DEFAULT 0;
ALTER TABLE members ADD COLUMN attention_seen INTEGER NOT NULL DEFAULT 0;
ALTER TABLE members ADD COLUMN attention_acknowledged INTEGER NOT NULL DEFAULT 0;
CREATE TABLE need_dismissals (
    swarm_id TEXT NOT NULL REFERENCES swarms(id) ON DELETE CASCADE,
    need_key TEXT NOT NULL,
    occurrence TEXT NOT NULL,
    PRIMARY KEY (swarm_id, need_key, occurrence)
);

-- +goose Down
DROP TABLE need_dismissals;
ALTER TABLE members DROP COLUMN pending_credentials;
ALTER TABLE members DROP COLUMN attention_acknowledged;
ALTER TABLE members DROP COLUMN attention_seen;
