-- +goose Up
-- create "browser_profiles" table
CREATE TABLE `browser_profiles` (`profile_id` text NOT NULL, `id` text NOT NULL, `name` text NOT NULL, `kind` text NOT NULL, `partition_hash` text NOT NULL, `profile_gen` integer NOT NULL DEFAULT 1, `cookie_sync_blob` blob NULL, `cookie_synced_at` integer NULL, `created_at` integer NOT NULL, `updated_at` integer NOT NULL, PRIMARY KEY (`profile_id`, `id`), CHECK (kind IN ('persistent')));
-- create "browser_tabs" table
CREATE TABLE `browser_tabs` (`id` text NULL, `profile_id` text NOT NULL, `browser_profile` text NOT NULL, `creator_kind` text NOT NULL, `creator_id` text NOT NULL, `owner_session_id` text NOT NULL DEFAULT '', `owner_loop_run_id` text NOT NULL DEFAULT '', `autonomous` integer NOT NULL DEFAULT 0, `vault_tainted` integer NOT NULL DEFAULT 0, `tainted_secret_refs_json` text NOT NULL DEFAULT '[]', `last_url` text NOT NULL DEFAULT '', `title` text NOT NULL DEFAULT '', `viewport_json` text NOT NULL, `zoom` real NOT NULL DEFAULT 1.0, `color_scheme` text NOT NULL DEFAULT 'system', `opener_tab_id` text NULL, `closed_at` integer NULL, `created_at` integer NOT NULL, `updated_at` integer NOT NULL, PRIMARY KEY (`id`), CHECK (json_valid(tainted_secret_refs_json)));
-- create index "idx_browser_tabs_profile_open" to table: "browser_tabs"
CREATE INDEX `idx_browser_tabs_profile_open` ON `browser_tabs` (`profile_id`, `closed_at`, `updated_at` DESC);
-- create index "idx_browser_tabs_loop_run" to table: "browser_tabs"
CREATE INDEX `idx_browser_tabs_loop_run` ON `browser_tabs` (`owner_loop_run_id`) WHERE owner_loop_run_id != '' AND closed_at IS NULL;
-- create "browser_artifacts" table
CREATE TABLE `browser_artifacts` (`id` text NULL, `tab_id` text NULL, `profile_id` text NOT NULL, `kind` text NOT NULL, `filename` text NOT NULL, `mime_type` text NOT NULL, `digest` text NOT NULL, `path` text NOT NULL, `bytes` integer NOT NULL, `created_at` integer NOT NULL, `expires_at` integer NOT NULL, PRIMARY KEY (`id`), CHECK (kind IN ('screenshot','download','annotation')));
-- create index "idx_browser_artifacts_profile" to table: "browser_artifacts"
CREATE INDEX `idx_browser_artifacts_profile` ON `browser_artifacts` (`profile_id`, `created_at` DESC);
-- create index "idx_browser_artifacts_expires" to table: "browser_artifacts"
CREATE INDEX `idx_browser_artifacts_expires` ON `browser_artifacts` (`expires_at`, `id`);
-- create "browser_journal_entries" table
CREATE TABLE `browser_journal_entries` (`id` text NULL, `tab_id` text NOT NULL, `profile_id` text NOT NULL, `actor_kind` text NOT NULL, `actor_id` text NOT NULL, `session_id` text NULL, `loop_run_id` text NULL, `kind` text NOT NULL, `url` text NOT NULL, `summary` text NOT NULL, `detail_json` text NULL, `artifact_id` text NULL, `duration_ms` integer NOT NULL DEFAULT 0, `created_at` integer NOT NULL, PRIMARY KEY (`id`), CONSTRAINT `0` FOREIGN KEY (`artifact_id`) REFERENCES `browser_artifacts` (`id`) ON UPDATE NO ACTION ON DELETE SET NULL);
-- create index "idx_browser_journal_tab_time" to table: "browser_journal_entries"
CREATE INDEX `idx_browser_journal_tab_time` ON `browser_journal_entries` (`profile_id`, `tab_id`, `created_at` DESC, `id` DESC);
-- create index "idx_browser_journal_session" to table: "browser_journal_entries"
CREATE INDEX `idx_browser_journal_session` ON `browser_journal_entries` (`profile_id`, `session_id`, `created_at` DESC);
-- create index "idx_browser_journal_created" to table: "browser_journal_entries"
CREATE INDEX `idx_browser_journal_created` ON `browser_journal_entries` (`created_at`, `id`);
-- create "browser_recent_urls" table
CREATE TABLE `browser_recent_urls` (`profile_id` text NOT NULL, `url` text NOT NULL, `title` text NOT NULL, `favicon_url` text NULL, `visited_at` integer NOT NULL, PRIMARY KEY (`profile_id`, `url`));
-- create "browser_login_requests" table
CREATE TABLE `browser_login_requests` (`id` text NULL, `tab_id` text NOT NULL, `profile_id` text NOT NULL, `requester_actor_kind` text NOT NULL, `requester_actor_id` text NOT NULL, `session_id` text NULL, `reason` text NOT NULL, `expected_url_pattern` text NOT NULL DEFAULT '', `status` text NOT NULL, `delivery_mode` text NOT NULL, `delivery_state` text NOT NULL DEFAULT 'pending', `created_at` integer NOT NULL, `deadline_at` integer NOT NULL, `resolved_at` integer NULL, `resolved_by_actor_id` text NULL, PRIMARY KEY (`id`), CHECK (status IN ('pending','completed','canceled','timed_out','tab_closed','interrupted')), CHECK (delivery_mode IN ('inline','wake')), CHECK (delivery_state IN ('pending','delivered','acknowledged')));
-- create index "idx_browser_login_one_pending" to table: "browser_login_requests"
CREATE UNIQUE INDEX `idx_browser_login_one_pending` ON `browser_login_requests` (`profile_id`, `tab_id`) WHERE status = 'pending';
-- apply declarative trigger "browser_artifacts_profile_owner_immutable" on table "browser_artifacts"
-- +goose StatementBegin
CREATE TRIGGER browser_artifacts_profile_owner_immutable
BEFORE UPDATE OF profile_id ON browser_artifacts
WHEN NEW.profile_id <> OLD.profile_id
BEGIN SELECT RAISE(ABORT, 'profile_owner_immutable'); END;
-- +goose StatementEnd
-- apply declarative trigger "browser_journal_entries_profile_owner_immutable" on table "browser_journal_entries"
-- +goose StatementBegin
CREATE TRIGGER browser_journal_entries_profile_owner_immutable
BEFORE UPDATE OF profile_id ON browser_journal_entries
WHEN NEW.profile_id <> OLD.profile_id
BEGIN SELECT RAISE(ABORT, 'profile_owner_immutable'); END;
-- +goose StatementEnd
-- apply declarative trigger "browser_login_requests_profile_owner_immutable" on table "browser_login_requests"
-- +goose StatementBegin
CREATE TRIGGER browser_login_requests_profile_owner_immutable
BEFORE UPDATE OF profile_id ON browser_login_requests
WHEN NEW.profile_id <> OLD.profile_id
BEGIN SELECT RAISE(ABORT, 'profile_owner_immutable'); END;
-- +goose StatementEnd
-- apply declarative trigger "browser_profiles_profile_owner_immutable" on table "browser_profiles"
-- +goose StatementBegin
CREATE TRIGGER browser_profiles_profile_owner_immutable
BEFORE UPDATE OF profile_id ON browser_profiles
WHEN NEW.profile_id <> OLD.profile_id
BEGIN SELECT RAISE(ABORT, 'profile_owner_immutable'); END;
-- +goose StatementEnd
-- apply declarative trigger "browser_recent_urls_limit" on table "browser_recent_urls"
-- +goose StatementBegin
CREATE TRIGGER browser_recent_urls_limit
AFTER INSERT ON browser_recent_urls
BEGIN
	DELETE FROM browser_recent_urls WHERE profile_id = NEW.profile_id AND url IN (
		SELECT url FROM browser_recent_urls WHERE profile_id = NEW.profile_id
		ORDER BY visited_at DESC, url LIMIT -1 OFFSET 32
	);
END;
-- +goose StatementEnd
-- apply declarative trigger "browser_recent_urls_profile_owner_immutable" on table "browser_recent_urls"
-- +goose StatementBegin
CREATE TRIGGER browser_recent_urls_profile_owner_immutable
BEFORE UPDATE OF profile_id ON browser_recent_urls
WHEN NEW.profile_id <> OLD.profile_id
BEGIN SELECT RAISE(ABORT, 'profile_owner_immutable'); END;
-- +goose StatementEnd
-- apply declarative trigger "browser_tabs_profile_owner_immutable" on table "browser_tabs"
-- +goose StatementBegin
CREATE TRIGGER browser_tabs_profile_owner_immutable
BEFORE UPDATE OF profile_id ON browser_tabs
WHEN NEW.profile_id <> OLD.profile_id
BEGIN SELECT RAISE(ABORT, 'profile_owner_immutable'); END;
-- +goose StatementEnd
