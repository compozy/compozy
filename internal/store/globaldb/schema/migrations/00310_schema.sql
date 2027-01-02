-- +goose Up
-- add column "attempt" to table: "automation_change_effects"
ALTER TABLE `automation_change_effects` ADD COLUMN `attempt` integer NOT NULL DEFAULT 1;
