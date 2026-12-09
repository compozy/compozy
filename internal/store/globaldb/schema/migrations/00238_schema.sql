-- +goose Up
-- add column "checkpoint_json" to table: "session_move_routes"
ALTER TABLE `session_move_routes` ADD COLUMN `checkpoint_json` text NOT NULL DEFAULT '';
