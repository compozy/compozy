-- +goose Up
-- add column "pending_reply_marker" to table: "session_prompt_reply_watches"
ALTER TABLE `session_prompt_reply_watches` ADD COLUMN `pending_reply_marker` text NULL;
