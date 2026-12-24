-- +goose Up
ALTER TABLE agent_heartbeat_wake_events ADD COLUMN sources_asked INTEGER CHECK (sources_asked >= 0);
ALTER TABLE agent_heartbeat_wake_events ADD COLUMN source_outcomes_failed INTEGER NOT NULL DEFAULT 0 CHECK (source_outcomes_failed IN (0, 1));
ALTER TABLE agent_instance_wake_state ADD COLUMN sources_asked INTEGER CHECK (sources_asked >= 0);
ALTER TABLE agent_instance_wake_state ADD COLUMN source_outcomes_failed INTEGER NOT NULL DEFAULT 0 CHECK (source_outcomes_failed IN (0, 1));
-- create "agent_heartbeat_source_outcomes" table
CREATE TABLE `agent_heartbeat_source_outcomes` (`check_id` text NOT NULL, `instance_id` text NOT NULL, `source_id` text NOT NULL, `polled` integer NOT NULL, `result` text NOT NULL, `items` integer NOT NULL DEFAULT 0, `items_missing` integer NOT NULL DEFAULT 0, `error_code` text NOT NULL DEFAULT '', `error_detail` text NOT NULL DEFAULT '', `last_success_at` text NOT NULL DEFAULT '', `created_at` text NOT NULL, `expires_at` text NOT NULL, PRIMARY KEY (`check_id`, `source_id`), CONSTRAINT `0` FOREIGN KEY (`instance_id`) REFERENCES `agent_instances` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (polled IN (0, 1)), CHECK (items >= 0), CHECK (items_missing >= 0));
-- create index "idx_heartbeat_source_outcomes_instance_created" to table: "agent_heartbeat_source_outcomes"
CREATE INDEX `idx_heartbeat_source_outcomes_instance_created` ON `agent_heartbeat_source_outcomes` (`instance_id`, `created_at`);
-- create index "idx_heartbeat_source_outcomes_expires" to table: "agent_heartbeat_source_outcomes"
CREATE INDEX `idx_heartbeat_source_outcomes_expires` ON `agent_heartbeat_source_outcomes` (`expires_at`);
