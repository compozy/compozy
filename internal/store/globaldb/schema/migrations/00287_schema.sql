-- +goose Up
-- create "case_pull_request_pending" table
CREATE TABLE `case_pull_request_pending` (`seq` integer NULL PRIMARY KEY AUTOINCREMENT, `workspace_id` text NOT NULL, `repo_key` text NOT NULL, `branch` text NOT NULL, `origin_only` integer NOT NULL, `canonical_origin` text NOT NULL, `pr_number` integer NULL, `url` text NOT NULL, `title` text NOT NULL, `state` text NOT NULL, `observed_at` text NULL, `recorded_at` text NOT NULL, CONSTRAINT `0` FOREIGN KEY (`workspace_id`, `repo_key`, `branch`) REFERENCES `forge_pull_requests` (`workspace_id`, `repo_key`, `branch`) ON UPDATE NO ACTION ON DELETE CASCADE);
-- create index "idx_case_pull_request_pending_source" to table: "case_pull_request_pending"
CREATE INDEX `idx_case_pull_request_pending_source` ON `case_pull_request_pending` (`workspace_id`, `repo_key`, `branch`);
