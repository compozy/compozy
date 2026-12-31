-- +goose Up
-- Preserve queue rowids and the goal input batch cutoff.
ALTER TABLE session_input_queue ADD COLUMN quota_wait_json TEXT CHECK (quota_wait_json IS NULL OR json_valid(quota_wait_json));
ALTER TABLE session_input_queue ADD COLUMN quota_restored_turn_id TEXT NOT NULL DEFAULT '';
-- create index "uq_session_input_queue_quota_wait_message" to table: "session_input_queue"
CREATE UNIQUE INDEX `uq_session_input_queue_quota_wait_message` ON `session_input_queue` (`session_id`, `message_id`) WHERE quota_wait_json IS NOT NULL AND message_id <> '';
