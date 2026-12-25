-- +goose Up
-- drop index "idx_tool_processes_extension" from table: "tool_processes"
DROP INDEX `idx_tool_processes_extension`;
-- create index "idx_tool_processes_extension" to table: "tool_processes"
CREATE INDEX `idx_tool_processes_extension` ON `tool_processes` (`extension_name`) WHERE extension_name <> '';
-- drop index "idx_tool_processes_hook" from table: "tool_processes"
DROP INDEX `idx_tool_processes_hook`;
-- create index "idx_tool_processes_hook" to table: "tool_processes"
CREATE INDEX `idx_tool_processes_hook` ON `tool_processes` (`hook_name`) WHERE hook_name <> '';
-- drop index "idx_tool_processes_terminal" from table: "tool_processes"
DROP INDEX `idx_tool_processes_terminal`;
-- create index "idx_tool_processes_terminal" to table: "tool_processes"
CREATE INDEX `idx_tool_processes_terminal` ON `tool_processes` (`terminal_id`) WHERE terminal_id <> '';
-- drop index "idx_tool_processes_tool_call" from table: "tool_processes"
DROP INDEX `idx_tool_processes_tool_call`;
-- create index "idx_tool_processes_tool_call" to table: "tool_processes"
CREATE INDEX `idx_tool_processes_tool_call` ON `tool_processes` (`tool_call_id`) WHERE tool_call_id <> '';
-- create index "idx_session_subagents_live" to table: "session_subagents"
CREATE INDEX `idx_session_subagents_live` ON `session_subagents` (`origin`, `created_at`, `id`) WHERE status IN ('queued', 'running', 'waiting');
-- create index "idx_session_subagents_delivery_pending" to table: "session_subagents"
CREATE INDEX `idx_session_subagents_delivery_pending` ON `session_subagents` (`created_at`, `id`) WHERE delivery = 'pending';
-- create index "idx_session_input_queue_dispatching" to table: "session_input_queue"
CREATE INDEX `idx_session_input_queue_dispatching` ON `session_input_queue` (`session_id`, `enqueued_at`, `id`) WHERE status = 'dispatching';
-- create index "idx_session_input_queue_session_message" to table: "session_input_queue"
CREATE INDEX `idx_session_input_queue_session_message` ON `session_input_queue` (`session_id`, `message_id`) WHERE message_id <> '';
-- create index "idx_session_input_queue_human_turn" to table: "session_input_queue"
CREATE INDEX `idx_session_input_queue_human_turn` ON `session_input_queue` (`session_id`, `turn_id`) WHERE origin_class = 'human' AND status IN ('dispatching', 'sent');
-- create index "idx_reply_watches_pending" to table: "session_prompt_reply_watches"
CREATE INDEX `idx_reply_watches_pending` ON `session_prompt_reply_watches` (`created_at`, `id`) WHERE state IN ('armed', 'fired');
-- create index "idx_reply_watches_target_pending" to table: "session_prompt_reply_watches"
CREATE INDEX `idx_reply_watches_target_pending` ON `session_prompt_reply_watches` (`target_session_id`, `created_at`, `id`) WHERE state IN ('armed', 'fired');
-- create index "idx_reply_watches_rearm" to table: "session_prompt_reply_watches"
CREATE INDEX `idx_reply_watches_rearm` ON `session_prompt_reply_watches` (`admission_id`) WHERE state = 'abandoned' AND abandon_reason = 'send_failed';
-- create index "idx_loop_executions_open" to table: "loop_executions"
CREATE INDEX `idx_loop_executions_open` ON `loop_executions` (`queued_at`, `id`) WHERE status IN ('queued', 'claimed', 'starting', 'running');
-- drop index "idx_sessions_parent" from table: "sessions"
DROP INDEX `idx_sessions_parent`;
-- create index "idx_sessions_parent" to table: "sessions"
CREATE INDEX `idx_sessions_parent` ON `sessions` (`parent_session_id`, `workspace_id`, `profile_id`, `lineage_kind`, `id`, `name`, `worktree_id`, `branch`) WHERE parent_session_id IS NOT NULL;
-- create index "idx_sessions_failure_summary" to table: "sessions"
CREATE INDEX `idx_sessions_failure_summary` ON `sessions` (`updated_at` DESC, `created_at` DESC, `id` DESC, `profile_id`, `failure_kind`) WHERE failure_kind IS NOT NULL AND failure_kind <> '';
