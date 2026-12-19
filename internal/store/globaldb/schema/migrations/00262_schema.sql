-- +goose Up
-- disable the enforcement of foreign-keys constraints
PRAGMA foreign_keys = off;
-- Preserve queue rowids and the goal input batch cutoff.
ALTER TABLE session_prompt_admissions ADD COLUMN browser_annotations_json TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(browser_annotations_json));
ALTER TABLE session_input_queue ADD COLUMN browser_annotations_json TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(browser_annotations_json));
-- create "new_session_monitors" table
CREATE TABLE `new_session_monitors` (`id` text NOT NULL, `session_id` text NOT NULL, `workspace_id` text NOT NULL, `profile_id` text NOT NULL, `kind` text NOT NULL, `description` text NOT NULL, `terminal_id` text NOT NULL DEFAULT '', `until` text NOT NULL DEFAULT '', `pattern` text NOT NULL DEFAULT '', `timeout_ms` integer NOT NULL DEFAULT 0, `status` text NOT NULL, `created_at` text NOT NULL, `deadline_at` text NOT NULL, `fired_at` text NOT NULL DEFAULT '', `reason` text NOT NULL DEFAULT '', `exit_code` integer NULL, `owner_binding` text NOT NULL DEFAULT '', `owner_check_failed_at` text NOT NULL DEFAULT '', `version` integer NOT NULL, `branch` text NOT NULL DEFAULT '', `repo_key` text NOT NULL DEFAULT '', `pr_cursor` text NOT NULL DEFAULT '', `fire_count` integer NOT NULL DEFAULT 0, `last_fired_at` text NOT NULL DEFAULT '', `target_session_ids` text NOT NULL DEFAULT '[]', `states` text NOT NULL DEFAULT '[]', `targets` text NOT NULL DEFAULT '[]', `target_scopes` text NOT NULL DEFAULT '[]', `browser_tab_id` text NOT NULL DEFAULT '', `status_min` integer NOT NULL DEFAULT 0, PRIMARY KEY (`id`), CHECK (kind IN ('terminal', 'timer', 'pull_request', 'session', 'browser')), CHECK (status IN ('active', 'delivering', 'fired', 'canceled', 'undelivered', 'interrupted')));
-- copy rows from old table "session_monitors" to new temporary table "new_session_monitors"
INSERT INTO `new_session_monitors` (`id`, `session_id`, `workspace_id`, `profile_id`, `kind`, `description`, `terminal_id`, `until`, `pattern`, `timeout_ms`, `status`, `created_at`, `deadline_at`, `fired_at`, `reason`, `exit_code`, `owner_binding`, `owner_check_failed_at`, `version`, `branch`, `repo_key`, `pr_cursor`, `fire_count`, `last_fired_at`, `target_session_ids`, `states`, `targets`, `target_scopes`) SELECT `id`, `session_id`, `workspace_id`, `profile_id`, `kind`, `description`, `terminal_id`, `until`, `pattern`, `timeout_ms`, `status`, `created_at`, `deadline_at`, `fired_at`, `reason`, `exit_code`, `owner_binding`, `owner_check_failed_at`, `version`, `branch`, `repo_key`, `pr_cursor`, `fire_count`, `last_fired_at`, `target_session_ids`, `states`, `targets`, `target_scopes` FROM `session_monitors`;
-- drop "session_monitors" table after copying rows
DROP TABLE `session_monitors`;
-- rename temporary table "new_session_monitors" to "session_monitors"
ALTER TABLE `new_session_monitors` RENAME TO `session_monitors`;
-- create index "idx_session_monitors_session" to table: "session_monitors"
CREATE INDEX `idx_session_monitors_session` ON `session_monitors` (`session_id`);
-- create index "idx_session_monitors_status" to table: "session_monitors"
CREATE INDEX `idx_session_monitors_status` ON `session_monitors` (`status`, `fired_at`);
-- create "vault_browser_policies" table
CREATE TABLE `vault_browser_policies` (`profile_id` text NOT NULL, `workspace_id` text NOT NULL, `ref` text NOT NULL, `allowed_origins_json` text NOT NULL, `created_at` integer NOT NULL, `updated_at` integer NOT NULL, PRIMARY KEY (`profile_id`, `workspace_id`, `ref`), CONSTRAINT `0` FOREIGN KEY (`ref`) REFERENCES `vault_secrets` (`ref`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (json_valid(allowed_origins_json)));
-- create index "idx_vault_browser_policies_ref" to table: "vault_browser_policies"
CREATE INDEX `idx_vault_browser_policies_ref` ON `vault_browser_policies` (`ref`);
-- create index "idx_vault_browser_policies_workspace" to table: "vault_browser_policies"
CREATE INDEX `idx_vault_browser_policies_workspace` ON `vault_browser_policies` (`workspace_id`);
-- create "pending_desktop_partition_purges" table
CREATE TABLE `pending_desktop_partition_purges` (`purge_id` text NULL, `partition` text NOT NULL, `profile_id` text NOT NULL, `workspace_id` text NOT NULL, `profile_gen` integer NOT NULL, `status` text NOT NULL DEFAULT 'staged', `requested_at` integer NOT NULL, `acknowledged_at` integer NULL, PRIMARY KEY (`purge_id`), CHECK (status IN ('staged','pending','acknowledged')));
-- create index "idx_desktop_partition_purges_status" to table: "pending_desktop_partition_purges"
CREATE INDEX `idx_desktop_partition_purges_status` ON `pending_desktop_partition_purges` (`status`, `requested_at`, `purge_id`);
-- create index "idx_desktop_partition_purges_partition" to table: "pending_desktop_partition_purges"
CREATE INDEX `idx_desktop_partition_purges_partition` ON `pending_desktop_partition_purges` (`partition`) WHERE status = 'pending';
-- enable back the enforcement of foreign-keys constraints
PRAGMA foreign_keys = on;
