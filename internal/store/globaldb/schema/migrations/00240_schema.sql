-- +goose Up
-- add column "annotation_namespace" to table: "sessions"
ALTER TABLE `sessions` ADD COLUMN `annotation_namespace` text NULL;
-- add column "annotation_key" to table: "sessions"
ALTER TABLE `sessions` ADD COLUMN `annotation_key` text NULL;
-- add column "annotation_kind" to table: "sessions"
ALTER TABLE `sessions` ADD COLUMN `annotation_kind` text NULL;
-- add column "annotation_name" to table: "sessions"
ALTER TABLE `sessions` ADD COLUMN `annotation_name` text NULL;
-- add column "annotation_fold" to table: "sessions"
ALTER TABLE `sessions` ADD COLUMN `annotation_fold` boolean NOT NULL DEFAULT 0;
-- add column "annotation_intent" to table: "sessions"
ALTER TABLE `sessions` ADD COLUMN `annotation_intent` text NULL;
-- create index "idx_sessions_annotation_identity" to table: "sessions"
CREATE UNIQUE INDEX `idx_sessions_annotation_identity` ON `sessions` (`workspace_id`, `annotation_namespace`, `annotation_key`, `annotation_name`) WHERE annotation_namespace IS NOT NULL;
-- create index "idx_sessions_annotation_group" to table: "sessions"
CREATE INDEX `idx_sessions_annotation_group` ON `sessions` (`annotation_namespace`, `annotation_key`);
