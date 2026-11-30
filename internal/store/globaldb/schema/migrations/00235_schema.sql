-- +goose Up
-- add column "name" to table: "remote_identity"
ALTER TABLE `remote_identity` ADD COLUMN `name` text NOT NULL DEFAULT '';
