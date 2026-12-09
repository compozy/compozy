-- +goose Up
-- add column "stop_actor" to table: "sessions"
ALTER TABLE `sessions` ADD COLUMN `stop_actor` text NULL;
-- add column "stop_seq" to table: "sessions"
ALTER TABLE `sessions` ADD COLUMN `stop_seq` integer NOT NULL DEFAULT 0;
