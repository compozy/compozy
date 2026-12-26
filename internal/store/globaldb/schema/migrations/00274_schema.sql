-- +goose Up
-- add column "supervisor_failure_json" to table: "extension_profile_enablement"
ALTER TABLE `extension_profile_enablement` ADD COLUMN `supervisor_failure_json` text NOT NULL DEFAULT '';
