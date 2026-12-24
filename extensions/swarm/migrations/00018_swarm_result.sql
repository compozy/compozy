-- +goose Up
ALTER TABLE swarms ADD COLUMN outcome TEXT CHECK (outcome IS NULL OR outcome IN ('delivered', 'partly', 'cancelled'));
ALTER TABLE swarms ADD COLUMN result_text TEXT;
ALTER TABLE swarms ADD COLUMN result_proof TEXT;

CREATE TABLE swarm_links (
    swarm_id TEXT NOT NULL REFERENCES swarms(id),
    position INTEGER NOT NULL,
    label TEXT NOT NULL,
    url TEXT NOT NULL,
    PRIMARY KEY (swarm_id, position)
);

CREATE TABLE swarm_left (
    swarm_id TEXT NOT NULL REFERENCES swarms(id),
    id INTEGER NOT NULL CHECK (id >= 1),
    title TEXT NOT NULL,
    detail TEXT,
    handled_at TEXT,
    PRIMARY KEY (swarm_id, id)
);

-- +goose Down
DROP TABLE swarm_left;
DROP TABLE swarm_links;
ALTER TABLE swarms DROP COLUMN result_proof;
ALTER TABLE swarms DROP COLUMN result_text;
ALTER TABLE swarms DROP COLUMN outcome;
