-- +goose Up
-- add column "branch_case_cutoff" to table: "forge_pull_requests"
ALTER TABLE `forge_pull_requests` ADD COLUMN `branch_case_cutoff` integer NULL;
-- add column "origin_case_cutoff" to table: "forge_pull_requests"
ALTER TABLE `forge_pull_requests` ADD COLUMN `origin_case_cutoff` integer NULL;
