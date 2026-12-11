-- +goose Up
-- add column "lifecycle_token" to table: "extension_profile_enablement"
ALTER TABLE `extension_profile_enablement` ADD COLUMN `lifecycle_token` text NOT NULL DEFAULT '';
-- add column "installation_token" to table: "extensions"
ALTER TABLE `extensions` ADD COLUMN `installation_token` text NOT NULL DEFAULT '';
