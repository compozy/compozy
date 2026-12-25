-- +goose Up
-- add column "checkout_identity_json" to table: "session_checkpoints"
ALTER TABLE `session_checkpoints` ADD COLUMN `checkout_identity_json` text NOT NULL DEFAULT '';
