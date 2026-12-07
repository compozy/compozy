-- +goose Up
-- create index "idx_tasks_profile_scope_workspace" to table: "tasks"
CREATE INDEX `idx_tasks_profile_scope_workspace` ON `tasks` (`profile_id`, `scope`, `workspace_id`, `status`);
-- create index "idx_tasks_workspace_scope" to table: "tasks"
CREATE INDEX `idx_tasks_workspace_scope` ON `tasks` (`workspace_id`, `scope`, `status`) WHERE workspace_id IS NOT NULL;
-- create index "idx_session_input_queue_board_pending" to table: "session_input_queue"
CREATE INDEX `idx_session_input_queue_board_pending` ON `session_input_queue` (`session_id`) WHERE status = 'dispatching' OR (status = 'queued' AND dispatchable = 1);
-- create index "idx_sessions_profile_workspace_active_recent" to table: "sessions"
CREATE INDEX `idx_sessions_profile_workspace_active_recent` ON `sessions` (`profile_id`, `workspace_id`, `updated_at` DESC, `created_at` DESC, `id` DESC) WHERE archived_at IS NULL AND parked_at IS NULL;
-- create index "idx_sessions_profile_active_recent" to table: "sessions"
CREATE INDEX `idx_sessions_profile_active_recent` ON `sessions` (`profile_id`, `updated_at` DESC, `created_at` DESC, `id` DESC) WHERE archived_at IS NULL AND parked_at IS NULL;
-- create index "idx_session_derivations_side" to table: "session_derivations"
CREATE INDEX `idx_session_derivations_side` ON `session_derivations` (`kind`) WHERE kind = 'side';
