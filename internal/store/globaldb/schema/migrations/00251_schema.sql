-- +goose Up
-- add column "native_resume_seq" to table: "session_subagents"
ALTER TABLE `session_subagents` ADD COLUMN `native_resume_seq` integer NOT NULL DEFAULT 0;
