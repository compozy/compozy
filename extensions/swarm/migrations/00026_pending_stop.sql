-- +goose Up
ALTER TABLE members ADD COLUMN pending_stop_role TEXT;
ALTER TABLE members ADD COLUMN pending_stop_after INTEGER;

-- +goose Down
ALTER TABLE members DROP COLUMN pending_stop_after;
ALTER TABLE members DROP COLUMN pending_stop_role;
