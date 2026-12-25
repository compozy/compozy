-- +goose Up
-- Both tables hold counts that triggers made from turn_spans and messages. The panel does not read them.
DROP TRIGGER panel_activity_checkpoint_delete;
DROP TRIGGER panel_activity_checkpoint_update;
DROP TRIGGER panel_activity_checkpoint_insert;
DROP TABLE panel_activity_checkpoints;
DROP TRIGGER messages_activity_count_update;
DROP TRIGGER messages_activity_count_delete;
DROP TRIGGER messages_activity_count_insert;
DROP TRIGGER turn_spans_activity_count_update;
DROP TRIGGER turn_spans_activity_count_delete;
DROP TRIGGER turn_spans_activity_count_insert;
DROP TABLE panel_activity_counts;

-- +goose Down
CREATE TABLE panel_activity_counts (
    swarm_id TEXT NOT NULL REFERENCES swarms(id),
    bucket INTEGER NOT NULL,
    items INTEGER NOT NULL CHECK (items >= 0),
    PRIMARY KEY (swarm_id, bucket)
);
INSERT INTO panel_activity_counts
SELECT swarm_id, bucket, SUM(items) FROM (
    SELECT swarm_id, unixepoch(started_at) / 60 AS bucket, COUNT(*) AS items
    FROM turn_spans WHERE unixepoch(started_at) IS NOT NULL GROUP BY swarm_id, bucket
    UNION ALL
    SELECT swarm_id, unixepoch(time) / 60 AS bucket, COUNT(*) AS items FROM messages
    WHERE unixepoch(time) IS NOT NULL AND author_kind IN ('lead', 'member', 'helper')
    GROUP BY swarm_id, bucket
) GROUP BY swarm_id, bucket;

-- +goose StatementBegin
CREATE TRIGGER turn_spans_activity_count_insert AFTER INSERT ON turn_spans BEGIN
    INSERT INTO panel_activity_counts(swarm_id, bucket, items)
        SELECT new.swarm_id, unixepoch(new.started_at) / 60, 1 WHERE unixepoch(new.started_at) IS NOT NULL
        ON CONFLICT (swarm_id, bucket) DO UPDATE SET items = items + 1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER turn_spans_activity_count_delete AFTER DELETE ON turn_spans BEGIN
    UPDATE panel_activity_counts SET items = items - 1
        WHERE swarm_id = old.swarm_id AND bucket = unixepoch(old.started_at) / 60;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER turn_spans_activity_count_update AFTER UPDATE OF started_at ON turn_spans
WHEN old.started_at IS NOT new.started_at BEGIN
    UPDATE panel_activity_counts SET items = items - 1
        WHERE swarm_id = old.swarm_id AND bucket = unixepoch(old.started_at) / 60;
    INSERT INTO panel_activity_counts(swarm_id, bucket, items)
        SELECT new.swarm_id, unixepoch(new.started_at) / 60, 1 WHERE unixepoch(new.started_at) IS NOT NULL
        ON CONFLICT (swarm_id, bucket) DO UPDATE SET items = items + 1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER messages_activity_count_insert AFTER INSERT ON messages BEGIN
    INSERT INTO panel_activity_counts(swarm_id, bucket, items)
        SELECT new.swarm_id, unixepoch(new.time) / 60, 1 WHERE unixepoch(new.time) IS NOT NULL AND new.author_kind IN ('lead', 'member', 'helper')
        ON CONFLICT (swarm_id, bucket) DO UPDATE SET items = items + 1;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER messages_activity_count_delete AFTER DELETE ON messages BEGIN
    UPDATE panel_activity_counts SET items = items - 1
        WHERE swarm_id = old.swarm_id AND bucket = unixepoch(old.time) / 60 AND old.author_kind IN ('lead', 'member', 'helper');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER messages_activity_count_update AFTER UPDATE OF time, author_kind ON messages
WHEN old.time IS NOT new.time OR old.author_kind IS NOT new.author_kind BEGIN
    UPDATE panel_activity_counts SET items = items - 1
        WHERE swarm_id = old.swarm_id AND bucket = unixepoch(old.time) / 60 AND old.author_kind IN ('lead', 'member', 'helper');
    INSERT INTO panel_activity_counts(swarm_id, bucket, items)
        SELECT new.swarm_id, unixepoch(new.time) / 60, 1 WHERE unixepoch(new.time) IS NOT NULL AND new.author_kind IN ('lead', 'member', 'helper')
        ON CONFLICT (swarm_id, bucket) DO UPDATE SET items = items + 1;
END;
-- +goose StatementEnd

CREATE TABLE panel_activity_checkpoints (
    swarm_id TEXT NOT NULL REFERENCES swarms(id),
    week INTEGER NOT NULL,
    items INTEGER NOT NULL CHECK (items >= 0),
    PRIMARY KEY (swarm_id, week)
);

INSERT INTO panel_activity_checkpoints
SELECT swarm_id, bucket / 10080, SUM(items)
FROM panel_activity_counts GROUP BY swarm_id, bucket / 10080;

-- +goose StatementBegin
CREATE TRIGGER panel_activity_checkpoint_insert AFTER INSERT ON panel_activity_counts BEGIN
    INSERT INTO panel_activity_checkpoints(swarm_id, week, items)
    VALUES (new.swarm_id, new.bucket / 10080, new.items)
    ON CONFLICT (swarm_id, week) DO UPDATE SET items = items + new.items;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER panel_activity_checkpoint_update AFTER UPDATE OF items ON panel_activity_counts BEGIN
    UPDATE panel_activity_checkpoints SET items = items + new.items - old.items
    WHERE swarm_id = new.swarm_id AND week = new.bucket / 10080;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER panel_activity_checkpoint_delete AFTER DELETE ON panel_activity_counts BEGIN
    UPDATE panel_activity_checkpoints SET items = items - old.items
    WHERE swarm_id = old.swarm_id AND week = old.bucket / 10080;
END;
-- +goose StatementEnd
