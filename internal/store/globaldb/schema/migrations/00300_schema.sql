-- +goose Up
-- create "native_app_grants" table
CREATE TABLE `native_app_grants` (`profile_id` text NOT NULL, `workspace_id` text NOT NULL, `agent_name` text NOT NULL, `platform` text NOT NULL, `app_id` text NOT NULL, `display_name` text NOT NULL, `access` text NOT NULL, `created_at` integer NOT NULL, PRIMARY KEY (`profile_id`, `workspace_id`, `agent_name`, `platform`, `app_id`), CONSTRAINT `0` FOREIGN KEY (`profile_id`) REFERENCES `profiles` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (trim(agent_name) <> ''), CHECK (access IN ('read', 'control')));
