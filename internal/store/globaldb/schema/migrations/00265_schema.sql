-- +goose Up
-- create index "idx_worktrees_owned_path" to table: "worktrees"
CREATE INDEX `idx_worktrees_owned_path` ON `worktrees` (`path`) WHERE state NOT IN ('removed', 'dismissed');
