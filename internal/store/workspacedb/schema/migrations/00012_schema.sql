-- +goose Up
-- add column "actor_computer_id" to table: "terminal_commands"
ALTER TABLE `terminal_commands` ADD COLUMN `actor_computer_id` text NOT NULL DEFAULT '';
-- add column "actor_computer_name" to table: "terminal_commands"
ALTER TABLE `terminal_commands` ADD COLUMN `actor_computer_name` text NOT NULL DEFAULT '';
