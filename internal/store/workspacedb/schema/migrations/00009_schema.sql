-- +goose Up
-- add column "requested_runtime" to table: "browser_tabs"
ALTER TABLE `browser_tabs` ADD COLUMN `requested_runtime` text NULL;
