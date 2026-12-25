-- +goose Up
ALTER TABLE turn_spans ADD COLUMN rate_limit TEXT;

-- +goose Down
ALTER TABLE turn_spans DROP COLUMN rate_limit;
