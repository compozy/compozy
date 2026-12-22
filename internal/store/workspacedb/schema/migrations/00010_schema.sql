-- +goose Up
-- add column "anchor_session_id" to table: "browser_tabs"
ALTER TABLE `browser_tabs` ADD COLUMN `anchor_session_id` text NOT NULL DEFAULT '';
-- add column "home_session_id" to table: "browser_tabs"
ALTER TABLE `browser_tabs` ADD COLUMN `home_session_id` text NULL;
-- add column "position" to table: "browser_tabs"
ALTER TABLE `browser_tabs` ADD COLUMN `position` integer NOT NULL DEFAULT 0;
-- add column "pinned" to table: "browser_tabs"
ALTER TABLE `browser_tabs` ADD COLUMN `pinned` integer NOT NULL DEFAULT 0;
-- add column "muted" to table: "browser_tabs"
ALTER TABLE `browser_tabs` ADD COLUMN `muted` integer NOT NULL DEFAULT 0;
-- add column "favicon_url" to table: "browser_tabs"
ALTER TABLE `browser_tabs` ADD COLUMN `favicon_url` text NOT NULL DEFAULT '';
-- add column "shelved_at" to table: "browser_tabs"
ALTER TABLE `browser_tabs` ADD COLUMN `shelved_at` integer NULL;
-- add column "close_reason" to table: "browser_tabs"
ALTER TABLE `browser_tabs` ADD COLUMN `close_reason` text NOT NULL DEFAULT '';
-- add column "revision" to table: "browser_tabs"
ALTER TABLE `browser_tabs` ADD COLUMN `revision` integer NOT NULL DEFAULT 1;
-- add column "life" to table: "browser_tabs"
ALTER TABLE `browser_tabs` ADD COLUMN `life` integer NOT NULL DEFAULT 1;
-- create index "idx_browser_tabs_home" to table: "browser_tabs"
CREATE INDEX `idx_browser_tabs_home` ON `browser_tabs` (`profile_id`, `home_session_id`, `closed_at`, `position`);
-- add column "close_reason" to table: "browser_login_requests"
ALTER TABLE `browser_login_requests` ADD COLUMN `close_reason` text NOT NULL DEFAULT '';
-- create "browser_tab_groups" table
CREATE TABLE `browser_tab_groups` (`profile_id` text NOT NULL, `home_session_id` text NOT NULL, `creator_key` text NOT NULL, `color` integer NOT NULL, `seq` integer NOT NULL, PRIMARY KEY (`profile_id`, `home_session_id`, `creator_key`));
-- apply declarative trigger "browser_tab_groups_profile_owner_immutable" on table "browser_tab_groups"
-- +goose StatementBegin
CREATE TRIGGER browser_tab_groups_profile_owner_immutable
BEFORE UPDATE OF profile_id ON browser_tab_groups
WHEN NEW.profile_id <> OLD.profile_id
BEGIN SELECT RAISE(ABORT, 'profile_owner_immutable'); END;
-- +goose StatementEnd
