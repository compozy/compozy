-- +goose Up
-- add column "failure_limit" to table: "automation_jobs"
ALTER TABLE `automation_jobs` ADD COLUMN `failure_limit` integer NOT NULL DEFAULT 0 CHECK (failure_limit >= 0);
