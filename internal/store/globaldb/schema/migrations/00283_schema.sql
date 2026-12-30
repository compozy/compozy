-- +goose Up
-- create index "idx_deleted_session_budget_lineage_instance" to table: "deleted_session_budget_lineage"
CREATE INDEX `idx_deleted_session_budget_lineage_instance` ON `deleted_session_budget_lineage` (`instance_id`, `profile_id`) WHERE instance_id IS NOT NULL;
-- create index "idx_sessions_instance" to table: "sessions"
CREATE INDEX `idx_sessions_instance` ON `sessions` (`instance_id`, `profile_id`) WHERE instance_id IS NOT NULL;
