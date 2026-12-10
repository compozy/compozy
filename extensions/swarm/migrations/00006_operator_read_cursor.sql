-- +goose Up
ALTER TABLE swarms ADD COLUMN operator_read_seq INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE swarms DROP COLUMN operator_read_seq;
