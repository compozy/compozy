-- +goose Up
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

-- +goose Down
DROP TRIGGER panel_activity_checkpoint_delete;
DROP TRIGGER panel_activity_checkpoint_update;
DROP TRIGGER panel_activity_checkpoint_insert;
DROP TABLE panel_activity_checkpoints;
