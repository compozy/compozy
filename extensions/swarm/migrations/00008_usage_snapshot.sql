-- +goose Up
ALTER TABLE swarms ADD COLUMN usage_snapshot TEXT;

-- +goose Down
ALTER TABLE swarms DROP COLUMN usage_snapshot;
