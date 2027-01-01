-- +goose Up
-- add column "placement_json" to table: "sessions"
ALTER TABLE `sessions` ADD COLUMN `placement_json` text NOT NULL DEFAULT '';
