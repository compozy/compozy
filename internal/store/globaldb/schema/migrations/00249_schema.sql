-- +goose Up
-- add column "has_token_telemetry" to table: "token_usage_receipts"
ALTER TABLE `token_usage_receipts` ADD COLUMN `has_token_telemetry` boolean NOT NULL DEFAULT FALSE;
