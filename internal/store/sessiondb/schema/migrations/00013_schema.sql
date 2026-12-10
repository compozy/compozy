-- +goose Up
-- create "component_blocks" table
CREATE TABLE `component_blocks` (`block_id` text NOT NULL, `dedupe_key` text NOT NULL, `origin` text NOT NULL, `component_id` text NOT NULL, `title` text NOT NULL, `extension` text NOT NULL, `extension_version` text NOT NULL, `tool_call_id` text NOT NULL DEFAULT '', `hosted_call_id` text NOT NULL DEFAULT '', `turn_id` text NOT NULL DEFAULT '', `openui_name` text NOT NULL DEFAULT '', `fence_index` integer NOT NULL DEFAULT 0, `node_path` text NOT NULL DEFAULT '', `entry_key` text NOT NULL DEFAULT '', `status` text NOT NULL, `claim_owner` text NOT NULL DEFAULT '', `error_code` text NOT NULL DEFAULT '', `live` integer NOT NULL DEFAULT 0, `props_json` text NOT NULL, `block_json` text NOT NULL DEFAULT '', `created_at` text NOT NULL, PRIMARY KEY (`block_id`), CHECK (status IN ('pending', 'ok', 'error')));
-- create index "component_blocks_dedupe_key" to table: "component_blocks"
CREATE UNIQUE INDEX `component_blocks_dedupe_key` ON `component_blocks` (`dedupe_key`);
-- create index "idx_component_blocks_pending" to table: "component_blocks"
CREATE INDEX `idx_component_blocks_pending` ON `component_blocks` (`claim_owner`) WHERE status = 'pending';
