-- +goose Up
-- add column "ignore_after" to table: "agent_instances"
ALTER TABLE `agent_instances` ADD COLUMN `ignore_after` integer NOT NULL DEFAULT 0;
-- Existing impressions must not start a wait during the upgrade.
UPDATE agent_instances SET ignore_after = CAST(unixepoch('subsec') * 1000000 AS INTEGER);
-- create "agent_notices" table
CREATE TABLE `agent_notices` (`notice_id` text NULL, `instance_id` text NOT NULL, `producer` text NOT NULL, `day` text NOT NULL, `decision` text NOT NULL, `counted` integer NOT NULL, `at` integer NOT NULL, PRIMARY KEY (`notice_id`), CONSTRAINT `0` FOREIGN KEY (`instance_id`) REFERENCES `agent_instances` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (producer IN ('report', 'direct')), CHECK (length(day) = 10), CHECK (decision IN ('sent', 'held_kind', 'held_daily', 'none')), CHECK (counted IN (0, 1)));
-- create index "idx_agent_notices_daily" to table: "agent_notices"
CREATE INDEX `idx_agent_notices_daily` ON `agent_notices` (`instance_id`, `day`, `counted`);
