-- +goose Up
-- add column "promoted_at" to table: "session_derivations"
ALTER TABLE `session_derivations` ADD COLUMN `promoted_at` text NULL;
-- add column "promoted_from_parent_id" to table: "session_derivations"
ALTER TABLE `session_derivations` ADD COLUMN `promoted_from_parent_id` text NULL;
-- add column "promoted_generation" to table: "session_derivations"
ALTER TABLE `session_derivations` ADD COLUMN `promoted_generation` integer NULL;
