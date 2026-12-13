-- +goose Up
ALTER TABLE outbox ADD COLUMN covered_seq INTEGER NOT NULL DEFAULT 0;
UPDATE outbox
SET covered_seq = MAX(first_unread_seq, COALESCE((
    SELECT MAX(m.seq) FROM messages m, json_each(m.mentions_json) mention
    WHERE m.swarm_id = outbox.swarm_id AND m.seq >= outbox.first_unread_seq
      AND mention.value = outbox.target_name
), 0))
WHERE reason IN ('mention', 'report')
  AND id IN (SELECT outstanding_wake_id FROM members WHERE outstanding_wake_id IS NOT NULL);

-- +goose Down
ALTER TABLE outbox DROP COLUMN covered_seq;
