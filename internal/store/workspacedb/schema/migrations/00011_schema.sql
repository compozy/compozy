-- +goose Up
-- disable the enforcement of foreign-keys constraints
PRAGMA foreign_keys = off;
-- create "new_browser_tabs" table
CREATE TABLE `new_browser_tabs` (`id` text NULL, `profile_id` text NOT NULL, `browser_profile` text NOT NULL, `creator_kind` text NOT NULL, `creator_id` text NOT NULL, `owner_session_id` text NOT NULL DEFAULT '', `owner_loop_run_id` text NOT NULL DEFAULT '', `autonomous` integer NOT NULL DEFAULT 0, `vault_tainted` integer NOT NULL DEFAULT 0, `tainted_secret_refs_json` text NOT NULL DEFAULT '[]', `last_url` text NOT NULL DEFAULT '', `title` text NOT NULL DEFAULT '', `viewport_json` text NOT NULL, `zoom` real NOT NULL DEFAULT 1.0, `color_scheme` text NOT NULL DEFAULT 'system', `opener_tab_id` text NULL, `closed_at` integer NULL, `created_at` integer NOT NULL, `updated_at` integer NOT NULL, `background` integer NULL, `last_url_failed` integer NULL, `requested_runtime` text NULL, `anchor_session_id` text NOT NULL DEFAULT '', `home_session_id` text NULL, `position` integer NOT NULL DEFAULT 0, `pinned` integer NOT NULL DEFAULT 0, `muted` integer NOT NULL DEFAULT 0, `favicon_url` text NOT NULL DEFAULT '', `shelved_at` integer NULL, `close_reason` text NOT NULL DEFAULT '', `revision` integer NOT NULL DEFAULT 1, `life` integer NOT NULL DEFAULT 1, `position_json` text NOT NULL DEFAULT '{}', PRIMARY KEY (`id`), CHECK (json_valid(tainted_secret_refs_json)), CHECK (json_valid(position_json)));
-- copy rows from old table "browser_tabs" to new temporary table "new_browser_tabs"
INSERT INTO `new_browser_tabs` (`id`, `profile_id`, `browser_profile`, `creator_kind`, `creator_id`, `owner_session_id`, `owner_loop_run_id`, `autonomous`, `vault_tainted`, `tainted_secret_refs_json`, `last_url`, `title`, `viewport_json`, `zoom`, `color_scheme`, `opener_tab_id`, `closed_at`, `created_at`, `updated_at`, `background`, `last_url_failed`, `requested_runtime`, `anchor_session_id`, `home_session_id`, `position`, `pinned`, `muted`, `favicon_url`, `shelved_at`, `close_reason`, `revision`, `life`) SELECT `id`, `profile_id`, `browser_profile`, `creator_kind`, `creator_id`, `owner_session_id`, `owner_loop_run_id`, `autonomous`, `vault_tainted`, `tainted_secret_refs_json`, `last_url`, `title`, `viewport_json`, `zoom`, `color_scheme`, `opener_tab_id`, `closed_at`, `created_at`, `updated_at`, `background`, `last_url_failed`, `requested_runtime`, `anchor_session_id`, `home_session_id`, `position`, `pinned`, `muted`, `favicon_url`, `shelved_at`, `close_reason`, `revision`, `life` FROM `browser_tabs`;
-- drop trigger "browser_tabs_profile_owner_immutable" before applying its declarative change
DROP TRIGGER IF EXISTS `browser_tabs_profile_owner_immutable`;
-- drop "browser_tabs" table after copying rows
DROP TABLE `browser_tabs`;
-- rename temporary table "new_browser_tabs" to "browser_tabs"
ALTER TABLE `new_browser_tabs` RENAME TO `browser_tabs`;
-- create index "idx_browser_tabs_home" to table: "browser_tabs"
CREATE INDEX `idx_browser_tabs_home` ON `browser_tabs` (`profile_id`, `home_session_id`, `closed_at`, `position`);
-- create index "idx_browser_tabs_profile_open" to table: "browser_tabs"
CREATE INDEX `idx_browser_tabs_profile_open` ON `browser_tabs` (`profile_id`, `closed_at`, `updated_at` DESC);
-- create index "idx_browser_tabs_loop_run" to table: "browser_tabs"
CREATE INDEX `idx_browser_tabs_loop_run` ON `browser_tabs` (`owner_loop_run_id`) WHERE owner_loop_run_id != '' AND closed_at IS NULL;
-- enable back the enforcement of foreign-keys constraints
PRAGMA foreign_keys = on;
-- apply declarative trigger "browser_tabs_profile_owner_immutable" on table "browser_tabs"
-- +goose StatementBegin
CREATE TRIGGER browser_tabs_profile_owner_immutable
BEFORE UPDATE OF profile_id ON browser_tabs
WHEN NEW.profile_id <> OLD.profile_id
BEGIN SELECT RAISE(ABORT, 'profile_owner_immutable'); END;
-- +goose StatementEnd
