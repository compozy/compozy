-- +goose Up
-- add column "input_digest" to table: "agent_instance_check_tool_calls"
ALTER TABLE `agent_instance_check_tool_calls` ADD COLUMN `input_digest` text NOT NULL DEFAULT '';
