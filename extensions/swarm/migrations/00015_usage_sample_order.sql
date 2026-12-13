-- +goose Up
ALTER TABLE swarms ADD COLUMN usage_sample_started_at TEXT;

-- +goose Down
ALTER TABLE swarms DROP COLUMN usage_sample_started_at;
