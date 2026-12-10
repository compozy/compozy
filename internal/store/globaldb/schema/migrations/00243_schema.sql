-- +goose Up
-- add column "extension_owner" to table: "worktrees"
ALTER TABLE `worktrees` ADD COLUMN `extension_owner` text NOT NULL DEFAULT '';
