-- +goose Up
-- add column "source_id" to table: "autonomy_events"
ALTER TABLE `autonomy_events` ADD COLUMN `source_id` text NULL;
-- drop index "idx_autonomy_events_dedupe" from table: "autonomy_events"
DROP INDEX `idx_autonomy_events_dedupe`;
-- create index "idx_autonomy_events_dedupe" to table: "autonomy_events"
CREATE UNIQUE INDEX idx_autonomy_events_dedupe
	ON autonomy_events (workspace_id, ifnull(task_set, ''), ifnull(task_id, ''), kind, ifnull(run_id, ''), ifnull("commit", ''), ifnull(source_id, ''));
