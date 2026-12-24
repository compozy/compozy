-- +goose Up
ALTER TABLE turn_spans ADD COLUMN provider TEXT;
ALTER TABLE turn_spans ADD COLUMN model TEXT;
ALTER TABLE turn_spans ADD COLUMN total_tokens INTEGER;

-- +goose Down
ALTER TABLE turn_spans DROP COLUMN total_tokens;
ALTER TABLE turn_spans DROP COLUMN model;
ALTER TABLE turn_spans DROP COLUMN provider;
