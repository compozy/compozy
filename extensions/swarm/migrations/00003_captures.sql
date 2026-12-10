-- +goose Up
CREATE TABLE captures (
    id TEXT PRIMARY KEY,
    swarm_id TEXT NOT NULL,
    seq INTEGER NOT NULL,
    author_name TEXT NOT NULL,
    series TEXT NOT NULL,
    caption TEXT NOT NULL,
    content_type TEXT NOT NULL,
    bytes INTEGER NOT NULL CHECK (bytes > 0),
    width INTEGER NOT NULL CHECK (width > 0),
    height INTEGER NOT NULL CHECK (height > 0),
    asset_id TEXT NOT NULL,
    thumb_asset_id TEXT NOT NULL,
    thumb_bytes INTEGER NOT NULL DEFAULT 0 CHECK (thumb_bytes >= 0),
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
    FOREIGN KEY (swarm_id, seq) REFERENCES messages(swarm_id, seq)
);
CREATE INDEX captures_swarm_seq ON captures (swarm_id, seq);

-- +goose Down
DROP TABLE captures;
