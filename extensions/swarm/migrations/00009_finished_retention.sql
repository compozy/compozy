-- +goose Up
CREATE TABLE capture_asset_deletes (
    asset_id TEXT PRIMARY KEY
);
CREATE TABLE swarm_retention_state (
    started_at TEXT NOT NULL
);
CREATE INDEX finished_swarms_retention ON swarms(finished_at) WHERE state = 'finished';

INSERT INTO swarm_retention_state (started_at) VALUES (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'));

-- +goose Down
DROP TABLE swarm_retention_state;
DROP INDEX finished_swarms_retention;
DROP TABLE capture_asset_deletes;
