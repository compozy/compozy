-- +goose Up
-- add column "last_url_failed" to table: "browser_tabs"
ALTER TABLE `browser_tabs` ADD COLUMN `last_url_failed` integer NULL;
