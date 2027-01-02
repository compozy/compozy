-- +goose Up
-- add column "files_json" to table: "session_subagents"
ALTER TABLE `session_subagents` ADD COLUMN `files_json` text NOT NULL DEFAULT '';
-- add column "file_return_json" to table: "session_subagents"
ALTER TABLE `session_subagents` ADD COLUMN `file_return_json` text NOT NULL DEFAULT '';
