-- +goose Up
-- create index "tool_targets_by_time" to table: "tool_targets"
CREATE INDEX `tool_targets_by_time` ON `tool_targets` (`kind`, `last_at` DESC);
