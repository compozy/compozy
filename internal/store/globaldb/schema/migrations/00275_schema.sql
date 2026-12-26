-- +goose Up
-- create "telemetry_deleted_sessions" table
CREATE TABLE `telemetry_deleted_sessions` (`session_id` text NOT NULL, `pending` integer NOT NULL DEFAULT 1, PRIMARY KEY (`session_id`), CHECK (pending IN (0, 1)));
-- create index "idx_pending_session_telemetry" to table: "telemetry_deleted_sessions"
CREATE INDEX `idx_pending_session_telemetry` ON `telemetry_deleted_sessions` (`session_id`) WHERE pending = 1;
