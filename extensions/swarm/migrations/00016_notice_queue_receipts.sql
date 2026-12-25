-- +goose Up
ALTER TABLE provider_notice_batches ADD COLUMN queue_entry_id TEXT;

-- +goose Down
ALTER TABLE provider_notice_batches DROP COLUMN queue_entry_id;
