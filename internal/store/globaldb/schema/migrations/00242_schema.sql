-- +goose Up
-- create "session_tool_grants" table
CREATE TABLE `session_tool_grants` (`id` text NULL, `session_id` text NOT NULL, `publisher` text NOT NULL, `tool_pattern` text NOT NULL, `source` text NOT NULL, `receipt_id` text NOT NULL, `created_at` text NOT NULL, `revoked_at` text NULL, PRIMARY KEY (`id`), CONSTRAINT `0` FOREIGN KEY (`session_id`) REFERENCES `sessions` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE);
-- create index "idx_session_tool_grants_receipt" to table: "session_tool_grants"
CREATE UNIQUE INDEX `idx_session_tool_grants_receipt` ON `session_tool_grants` (`session_id`, `publisher`, `tool_pattern`, `receipt_id`);
