-- +goose Up
-- create "mcp_auth_grant_rejections" table
CREATE TABLE `mcp_auth_grant_rejections` (`id` text NOT NULL, `scope` text NOT NULL, `scope_id` text NOT NULL, `owner` text NOT NULL, `server_name` text NOT NULL, `definition_fingerprint` text NOT NULL, `profile_id` text NULL, `workspace_id` text NOT NULL, `notify` boolean NOT NULL, `failure_class` text NOT NULL, `http_status` integer NOT NULL, `oauth_error` text NOT NULL, `attempts` integer NOT NULL, `occurred_at` text NOT NULL, PRIMARY KEY (`scope`, `scope_id`, `owner`, `server_name`), CONSTRAINT `0` FOREIGN KEY (`profile_id`) REFERENCES `profiles` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (scope IN ('user', 'workspace', 'profile', 'workspace_profile')));
-- create index "mcp_auth_grant_rejections_id" to table: "mcp_auth_grant_rejections"
CREATE UNIQUE INDEX `mcp_auth_grant_rejections_id` ON `mcp_auth_grant_rejections` (`id`);
