-- +goose Up
-- add column "terminal_command" to table: "session_monitors"
ALTER TABLE `session_monitors` ADD COLUMN `terminal_command` text NOT NULL DEFAULT '';
-- add column "terminal_cwd" to table: "session_monitors"
ALTER TABLE `session_monitors` ADD COLUMN `terminal_cwd` text NOT NULL DEFAULT '';
-- add column "awaiting_turn" to table: "session_monitors"
ALTER TABLE `session_monitors` ADD COLUMN `awaiting_turn` integer NOT NULL DEFAULT 0;
