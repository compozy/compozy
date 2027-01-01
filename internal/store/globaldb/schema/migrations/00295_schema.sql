-- +goose Up
-- add column "interactions_json" to table: "session_prompt_reply_watches"
ALTER TABLE `session_prompt_reply_watches` ADD COLUMN `interactions_json` text NOT NULL DEFAULT '[]';
