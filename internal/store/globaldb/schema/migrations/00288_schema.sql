-- +goose Up
-- create index "idx_case_pull_request_pending_slot" to table: "case_pull_request_pending"
CREATE INDEX `idx_case_pull_request_pending_slot` ON `case_pull_request_pending` (`workspace_id`, `repo_key`, `branch`, `origin_only`);
