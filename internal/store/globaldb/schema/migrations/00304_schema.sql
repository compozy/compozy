-- +goose Up
-- add column "event_id" to table: "agent_instance_proposal_picks"
ALTER TABLE `agent_instance_proposal_picks` ADD COLUMN `event_id` text NOT NULL DEFAULT '';
-- create index "idx_agent_instance_proposal_picks_event" to table: "agent_instance_proposal_picks"
CREATE UNIQUE INDEX `idx_agent_instance_proposal_picks_event` ON `agent_instance_proposal_picks` (`event_id`) WHERE event_id <> '';
-- add column "action_id" to table: "agent_instance_events"
ALTER TABLE `agent_instance_events` ADD COLUMN `action_id` text NOT NULL DEFAULT '';
-- add column "action_linked_by" to table: "agent_instance_events"
ALTER TABLE `agent_instance_events` ADD COLUMN `action_linked_by` text NOT NULL DEFAULT '';
-- add column "action_revision" to table: "agent_instance_events"
ALTER TABLE `agent_instance_events` ADD COLUMN `action_revision` text NOT NULL DEFAULT '';
-- add column "action_id" to table: "automation_jobs"
ALTER TABLE `automation_jobs` ADD COLUMN `action_id` text NOT NULL DEFAULT '';
-- add column "action_linked_by" to table: "automation_jobs"
ALTER TABLE `automation_jobs` ADD COLUMN `action_linked_by` text NOT NULL DEFAULT '';
