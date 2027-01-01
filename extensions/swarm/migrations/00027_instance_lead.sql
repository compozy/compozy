-- +goose Up
ALTER TABLE swarms ADD COLUMN instance_led INTEGER NOT NULL DEFAULT 0
    CHECK (instance_led = 0 OR (limit_spend_tokens IS NULL AND helpers_enabled = 0));

-- +goose Down
ALTER TABLE swarms DROP COLUMN instance_led;
