-- +goose Up
-- drop index "idx_sessions_annotation_identity" from table: "sessions"
DROP INDEX `idx_sessions_annotation_identity`;
-- create index "idx_sessions_annotation_identity" to table: "sessions"
CREATE UNIQUE INDEX `idx_sessions_annotation_identity` ON `sessions` (`workspace_id`, `profile_id`, `annotation_namespace`, `annotation_key`, `annotation_name`) WHERE annotation_namespace IS NOT NULL;
