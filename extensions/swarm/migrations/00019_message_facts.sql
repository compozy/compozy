-- +goose Up
ALTER TABLE groups ADD COLUMN kind TEXT;
ALTER TABLE messages ADD COLUMN headline TEXT;
ALTER TABLE messages ADD COLUMN via TEXT;
ALTER TABLE messages ADD COLUMN reply_to INTEGER;
ALTER TABLE members ADD COLUMN stopped_by TEXT;
ALTER TABLE turn_spans ADD COLUMN provider_error TEXT;
CREATE TABLE message_receipts (
    swarm_id TEXT NOT NULL,
    seq INTEGER NOT NULL,
    member_name TEXT NOT NULL,
    read_at TEXT,
    PRIMARY KEY (swarm_id, seq, member_name),
    FOREIGN KEY (swarm_id, seq) REFERENCES messages(swarm_id, seq),
    FOREIGN KEY (swarm_id, member_name) REFERENCES members(swarm_id, name)
);

-- +goose Down
DROP TABLE message_receipts;
ALTER TABLE turn_spans DROP COLUMN provider_error;
ALTER TABLE members DROP COLUMN stopped_by;
ALTER TABLE messages DROP COLUMN reply_to;
ALTER TABLE messages DROP COLUMN via;
ALTER TABLE messages DROP COLUMN headline;
ALTER TABLE groups DROP COLUMN kind;
