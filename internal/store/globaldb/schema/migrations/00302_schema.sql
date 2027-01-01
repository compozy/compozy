-- +goose Up
-- create "agent_memory_changes" table
CREATE TABLE `agent_memory_changes` (`seq` integer NULL PRIMARY KEY AUTOINCREMENT, `profile_id` text NOT NULL, `origin` text NOT NULL, `agent_name` text NOT NULL, `change_id` text NOT NULL, `created_at` integer NOT NULL, `author` text NOT NULL, `kind` text NOT NULL, `state` text NOT NULL, `undo_of` text NOT NULL DEFAULT '', `undone` integer NOT NULL DEFAULT 0, `lines_json` text NOT NULL, `archive_json` text NOT NULL, `sources_json` text NOT NULL, CONSTRAINT `0` FOREIGN KEY (`profile_id`) REFERENCES `profiles` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (author IN ('operator','agent','daemon')), CHECK (kind IN ('add','edit','remove','merge','archive','rollback','undo')), CHECK (state IN ('staged','applied')), CHECK (json_valid(lines_json)), CHECK (json_valid(archive_json)), CHECK (json_valid(sources_json)));
-- create index "agent_memory_changes_profile_id_origin_agent_name_change_id" to table: "agent_memory_changes"
CREATE UNIQUE INDEX `agent_memory_changes_profile_id_origin_agent_name_change_id` ON `agent_memory_changes` (`profile_id`, `origin`, `agent_name`, `change_id`);
-- create index "idx_agent_memory_changes_scope" to table: "agent_memory_changes"
CREATE INDEX `idx_agent_memory_changes_scope` ON `agent_memory_changes` (`profile_id`, `origin`, `agent_name`, `state`, `seq`);
-- create index "idx_agent_memory_staged" to table: "agent_memory_changes"
CREATE UNIQUE INDEX `idx_agent_memory_staged` ON `agent_memory_changes` (`profile_id`, `origin`, `agent_name`) WHERE state = 'staged';
-- create "agent_memory_extra_sources" table
CREATE TABLE `agent_memory_extra_sources` (`profile_id` text NOT NULL, `origin` text NOT NULL, `agent_name` text NOT NULL, `entry_digest` text NOT NULL, `position` integer NOT NULL, `import_id` text NOT NULL DEFAULT '', `session_id` text NOT NULL, `turn_id` text NOT NULL, `quote` text NOT NULL, `created_at` integer NOT NULL, PRIMARY KEY (`profile_id`, `origin`, `agent_name`, `entry_digest`, `position`), CONSTRAINT `0` FOREIGN KEY (`profile_id`) REFERENCES `profiles` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE);
-- create "agent_memory_tidy" table
CREATE TABLE `agent_memory_tidy` (`profile_id` text NOT NULL, `origin` text NOT NULL, `agent_name` text NOT NULL, `digest` text NOT NULL, `last_run` integer NOT NULL, PRIMARY KEY (`profile_id`, `origin`, `agent_name`), CONSTRAINT `0` FOREIGN KEY (`profile_id`) REFERENCES `profiles` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE);
