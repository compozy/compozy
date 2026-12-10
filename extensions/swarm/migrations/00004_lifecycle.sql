-- +goose Up
ALTER TABLE members ADD COLUMN retire_step INTEGER NOT NULL DEFAULT 0;
ALTER TABLE members ADD COLUMN retire_reason TEXT;
ALTER TABLE members ADD COLUMN finish_member INTEGER NOT NULL DEFAULT 0;
ALTER TABLE outbox ADD COLUMN refuse_human_stop INTEGER NOT NULL DEFAULT 0;

UPDATE outbox SET refuse_human_stop = EXISTS (
    SELECT 1 FROM messages
    WHERE messages.swarm_id = outbox.swarm_id AND messages.seq = outbox.first_unread_seq
        AND messages.author_kind IN ('member', 'helper')
) WHERE reason IN ('mention', 'report');

-- +goose Down
ALTER TABLE outbox DROP COLUMN refuse_human_stop;
ALTER TABLE members DROP COLUMN finish_member;
ALTER TABLE members DROP COLUMN retire_reason;
ALTER TABLE members DROP COLUMN retire_step;
