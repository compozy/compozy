-- +goose Up
-- add column "occurrence_day" to table: "agent_instance_wake_state"
ALTER TABLE `agent_instance_wake_state` ADD COLUMN `occurrence_day` text NOT NULL DEFAULT '';
-- add column "occurrence_zone" to table: "agent_instance_wake_state"
ALTER TABLE `agent_instance_wake_state` ADD COLUMN `occurrence_zone` text NOT NULL DEFAULT '';
-- create "agent_instance_day_cards" table
CREATE TABLE `agent_instance_day_cards` (`instance_id` text NOT NULL, `day` text NOT NULL, `time_zone` text NOT NULL, `anchor_report_id` text NOT NULL, `revision` integer NOT NULL, `sections_json` text NOT NULL, `checked_at` text NOT NULL, `updated_at` text NOT NULL, PRIMARY KEY (`instance_id`, `day`), CONSTRAINT `0` FOREIGN KEY (`instance_id`) REFERENCES `agent_instances` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (length(day) = 10), CHECK (revision >= 0), CHECK (json_valid(sections_json) AND json_type(sections_json) = 'array'));
-- create index "idx_agent_instance_day_cards_day" to table: "agent_instance_day_cards"
CREATE INDEX `idx_agent_instance_day_cards_day` ON `agent_instance_day_cards` (`day`);
-- create "agent_instance_day_card_keys" table
CREATE TABLE `agent_instance_day_card_keys` (`instance_id` text NOT NULL, `day` text NOT NULL, `key_digest` text NOT NULL, PRIMARY KEY (`instance_id`, `day`, `key_digest`), CONSTRAINT `0` FOREIGN KEY (`instance_id`, `day`) REFERENCES `agent_instance_day_cards` (`instance_id`, `day`) ON UPDATE NO ACTION ON DELETE CASCADE);
