-- +goose Up
-- drop index "idx_summaries_actor" from table: "event_summaries"
DROP INDEX `idx_summaries_actor`;
-- create index "idx_summaries_actor" to table: "event_summaries"
CREATE INDEX `idx_summaries_actor` ON `event_summaries` (`actor_kind`, `actor_id`) WHERE actor_kind <> '';
-- drop index "idx_summaries_provider_timestamp" from table: "event_summaries"
DROP INDEX `idx_summaries_provider_timestamp`;
-- drop index "idx_summaries_run" from table: "event_summaries"
DROP INDEX `idx_summaries_run`;
-- create index "idx_summaries_run" to table: "event_summaries"
CREATE INDEX `idx_summaries_run` ON `event_summaries` (`run_id`) WHERE run_id <> '';
-- drop index "idx_summaries_session" from table: "event_summaries"
DROP INDEX `idx_summaries_session`;
-- create index "idx_summaries_session" to table: "event_summaries"
CREATE INDEX `idx_summaries_session` ON `event_summaries` (`session_id`) WHERE session_id <> '';
-- drop index "idx_summaries_task" from table: "event_summaries"
DROP INDEX `idx_summaries_task`;
-- drop index "idx_summaries_workspace" from table: "event_summaries"
DROP INDEX `idx_summaries_workspace`;
-- create index "idx_summaries_workspace" to table: "event_summaries"
CREATE INDEX `idx_summaries_workspace` ON `event_summaries` (`workspace_id`) WHERE workspace_id <> '';
-- drop index "idx_summaries_worktree" from table: "event_summaries"
DROP INDEX `idx_summaries_worktree`;
-- create index "idx_summaries_worktree" to table: "event_summaries"
CREATE INDEX `idx_summaries_worktree` ON `event_summaries` (`worktree_id`) WHERE worktree_id <> '';
