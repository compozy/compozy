-- +goose Up
-- create index "idx_session_input_queue_pending_injection" to table: "session_input_queue"
CREATE INDEX `idx_session_input_queue_pending_injection` ON `session_input_queue` (`session_id`, `session_generation`, `mode`) WHERE status = 'sent' AND steer_delivery = 'pending_injection'
 AND origin_class <> 'human' AND COALESCE(owner_kind, '') <> 'goal';
