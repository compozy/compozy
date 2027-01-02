-- +goose Up
-- add column "owner_generation" to table: "agent_instances"
ALTER TABLE `agent_instances` ADD COLUMN `owner_generation` integer NOT NULL DEFAULT 1;
-- add column "moved_to_computer_id" to table: "agent_instances"
ALTER TABLE `agent_instances` ADD COLUMN `moved_to_computer_id` text NOT NULL DEFAULT '';
-- add column "moved_to_computer_name" to table: "agent_instances"
ALTER TABLE `agent_instances` ADD COLUMN `moved_to_computer_name` text NOT NULL DEFAULT '';
-- create "agent_instance_moves" table
CREATE TABLE `agent_instance_moves` (`move_id` text NOT NULL, `role` text NOT NULL, `instance_id` text NOT NULL, `profile_id` text NOT NULL, `workspace_id` text NOT NULL, `phase` text NOT NULL, `generation` integer NOT NULL, `attempt` integer NOT NULL DEFAULT 1, `deadline` integer NOT NULL, `source_computer_id` text NOT NULL, `target_computer_id` text NOT NULL, `payload_digest` text NOT NULL DEFAULT '', `decision_token` text NOT NULL, `previous_state_json` text NOT NULL DEFAULT '{}', `held_automation_json` text NOT NULL DEFAULT '{}', `receipts_json` text NOT NULL DEFAULT '{}', `missing_json` text NOT NULL DEFAULT '[]', `error_code` text NOT NULL DEFAULT '', `created_at` integer NOT NULL, `updated_at` integer NOT NULL, PRIMARY KEY (`move_id`), CHECK (role IN ('source', 'target')), CHECK (generation > 0));
-- create index "idx_agent_moves_pending" to table: "agent_instance_moves"
CREATE UNIQUE INDEX `idx_agent_moves_pending` ON `agent_instance_moves` (`instance_id`) WHERE phase NOT IN ('completed', 'failed', 'canceled', 'superseded');
-- create index "idx_agent_moves_history" to table: "agent_instance_moves"
CREATE INDEX `idx_agent_moves_history` ON `agent_instance_moves` (`instance_id`, `created_at` DESC);
