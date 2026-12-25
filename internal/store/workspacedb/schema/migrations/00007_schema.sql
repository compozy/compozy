-- +goose Up
-- add column "background" to table: "browser_tabs"
ALTER TABLE `browser_tabs` ADD COLUMN `background` integer NULL;
-- add column "dismissed_at" to table: "browser_artifacts"
ALTER TABLE `browser_artifacts` ADD COLUMN `dismissed_at` integer NULL;
-- add column "tab_title" to table: "browser_journal_entries"
ALTER TABLE `browser_journal_entries` ADD COLUMN `tab_title` text NULL;
-- add column "actor_label" to table: "browser_journal_entries"
ALTER TABLE `browser_journal_entries` ADD COLUMN `actor_label` text NULL;
-- add column "outcome" to table: "browser_journal_entries"
ALTER TABLE `browser_journal_entries` ADD COLUMN `outcome` text NULL;
-- add column "error_code" to table: "browser_journal_entries"
ALTER TABLE `browser_journal_entries` ADD COLUMN `error_code` text NULL;
