-- +goose Up
-- add column "labels_json" to table: "session_subagents"
ALTER TABLE `session_subagents` ADD COLUMN `labels_json` text NULL;
