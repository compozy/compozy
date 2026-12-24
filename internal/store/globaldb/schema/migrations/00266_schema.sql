-- +goose Up
-- create "browser_login_imports" table
CREATE TABLE `browser_login_imports` (`profile_id` text NOT NULL, `source` text NOT NULL DEFAULT '', `source_profile` text NOT NULL DEFAULT '', `source_profile_name` text NOT NULL DEFAULT '', `all_sites` integer NOT NULL DEFAULT 0, `chosen_sites` text NOT NULL DEFAULT '[]', `keep_in_sync` integer NOT NULL DEFAULT 0, `state` text NOT NULL DEFAULT 'none', `paused_reason` text NOT NULL DEFAULT '', `last_error_code` text NOT NULL DEFAULT '', `kept_count` integer NOT NULL DEFAULT 0, `offer_dismissed_at` integer NOT NULL DEFAULT 0, `last_synced_at` integer NOT NULL DEFAULT 0, `created_at` integer NOT NULL, `updated_at` integer NOT NULL, PRIMARY KEY (`profile_id`), CHECK (all_sites IN (0, 1)), CHECK (json_valid(chosen_sites)), CHECK (keep_in_sync IN (0, 1)), CHECK (state IN ('none', 'imported', 'active', 'paused')), CHECK (paused_reason IN (
    '', 'key_access', 'key_locked', 'key_lost', 'protection_missing',
    'source_missing', 'format_unknown', 'file_access'
  )), CHECK (kept_count >= 0));
-- create "browser_login_import_sites" table
CREATE TABLE `browser_login_import_sites` (`profile_id` text NOT NULL, `browser_profile` text NOT NULL, `runtime` text NOT NULL, `site` text NOT NULL, `status` text NOT NULL, `replace` integer NOT NULL DEFAULT 0, `updated_at` integer NOT NULL, PRIMARY KEY (`profile_id`, `browser_profile`, `runtime`, `site`), CHECK (runtime IN ('desktop', 'headless')), CHECK (status IN ('waiting', 'applying', 'imported', 'kept', 'excluded', 'removing')), CHECK (replace IN (0, 1)), CHECK (browser_profile <> 'compozy_agents' OR runtime = 'headless'));
-- create "browser_login_records" table
CREATE TABLE `browser_login_records` (`profile_id` text NOT NULL, `browser_profile` text NOT NULL, `site` text NOT NULL, `sealed` blob NOT NULL, `revision` text NOT NULL, `fingerprint` blob NOT NULL, `source_profile` text NOT NULL DEFAULT '', `profile_gen` integer NOT NULL, `updated_at` integer NOT NULL, PRIMARY KEY (`profile_id`, `browser_profile`, `site`), CHECK (revision <> ''), CHECK (profile_gen > 0));
-- apply declarative trigger "browser_login_import_sites_profile_owner_immutable" on table "browser_login_import_sites"
-- +goose StatementBegin
CREATE TRIGGER browser_login_import_sites_profile_owner_immutable
BEFORE UPDATE OF profile_id ON browser_login_import_sites
WHEN NEW.profile_id <> OLD.profile_id
BEGIN SELECT RAISE(ABORT, 'profile_owner_immutable'); END;
-- +goose StatementEnd
-- apply declarative trigger "browser_login_records_profile_owner_immutable" on table "browser_login_records"
-- +goose StatementBegin
CREATE TRIGGER browser_login_records_profile_owner_immutable
BEFORE UPDATE OF profile_id ON browser_login_records
WHEN NEW.profile_id <> OLD.profile_id
BEGIN SELECT RAISE(ABORT, 'profile_owner_immutable'); END;
-- +goose StatementEnd
