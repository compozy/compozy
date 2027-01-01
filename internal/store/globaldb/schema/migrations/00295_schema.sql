-- +goose Up
-- add column "terminal_id" to table: "session_process_observations"
ALTER TABLE `session_process_observations` ADD COLUMN `terminal_id` text NOT NULL DEFAULT '';
-- add column "terminal_run" to table: "session_process_observations"
ALTER TABLE `session_process_observations` ADD COLUMN `terminal_run` integer NOT NULL DEFAULT 0;
-- add column "terminal_run" to table: "session_monitors"
ALTER TABLE `session_monitors` ADD COLUMN `terminal_run` integer NOT NULL DEFAULT 1;
-- add column "kernel_token" to table: "terminal_records"
ALTER TABLE `terminal_records` ADD COLUMN `kernel_token` text NOT NULL DEFAULT '';
-- add column "output_clipped" to table: "terminal_records"
ALTER TABLE `terminal_records` ADD COLUMN `output_clipped` integer NOT NULL DEFAULT 0;
