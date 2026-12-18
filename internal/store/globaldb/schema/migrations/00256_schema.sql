-- +goose Up
-- add column "reason_code" to table: "dead_entities"
ALTER TABLE `dead_entities` ADD COLUMN `reason_code` text NOT NULL DEFAULT '';
