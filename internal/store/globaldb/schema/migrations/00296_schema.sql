-- +goose Up
-- add column "goal_link_id" to table: "loop_runs"
ALTER TABLE `loop_runs` ADD COLUMN `goal_link_id` text NOT NULL DEFAULT '';
-- add column "goal_request_key" to table: "loop_runs"
ALTER TABLE `loop_runs` ADD COLUMN `goal_request_key` text NOT NULL DEFAULT '';
-- add column "goal_objective_digest" to table: "loop_runs"
ALTER TABLE `loop_runs` ADD COLUMN `goal_objective_digest` text NOT NULL DEFAULT '';
-- create index "uq_loop_runs_goal_request" to table: "loop_runs"
CREATE UNIQUE INDEX `uq_loop_runs_goal_request` ON `loop_runs` (`goal_link_id`, `goal_request_key`) WHERE goal_link_id <> '' AND goal_request_key <> '';
-- create "agent_instance_goals" table
CREATE TABLE `agent_instance_goals` (`id` text NULL, `instance_id` text NOT NULL, `request_key` text NOT NULL, `session_id` text NOT NULL, `run_id` text NOT NULL DEFAULT '', `objective_digest` text NOT NULL, `start_json` text NOT NULL DEFAULT '', `start_attempts` integer NOT NULL DEFAULT 0, `cleared` integer NOT NULL DEFAULT 0, `worktree_id` text NOT NULL DEFAULT '', `branch` text NOT NULL DEFAULT '', `state` text NOT NULL, `result_report_id` text NOT NULL DEFAULT '', `created_at` text NOT NULL, `settled_at` text NOT NULL DEFAULT '', PRIMARY KEY (`id`), CONSTRAINT `0` FOREIGN KEY (`instance_id`) REFERENCES `agent_instances` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (length(request_key) > 0), CHECK (start_json = '' OR json_valid(start_json)), CHECK (start_attempts >= 0), CHECK (cleared IN (0,1)), CHECK (state IN ('reserved', 'active', 'settled', 'failed')));
-- create index "agent_instance_goals_session_id" to table: "agent_instance_goals"
CREATE UNIQUE INDEX `agent_instance_goals_session_id` ON `agent_instance_goals` (`session_id`);
-- create index "agent_instance_goals_instance_id_request_key" to table: "agent_instance_goals"
CREATE UNIQUE INDEX `agent_instance_goals_instance_id_request_key` ON `agent_instance_goals` (`instance_id`, `request_key`);
-- create index "uq_instance_open_goal" to table: "agent_instance_goals"
CREATE UNIQUE INDEX `uq_instance_open_goal` ON `agent_instance_goals` (`instance_id`) WHERE state IN ('reserved', 'active');
-- create index "idx_instance_goal_history" to table: "agent_instance_goals"
CREATE INDEX `idx_instance_goal_history` ON `agent_instance_goals` (`instance_id`, `created_at`, `id`);
