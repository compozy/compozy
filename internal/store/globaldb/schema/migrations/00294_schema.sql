-- +goose Up
-- create "session_interruptions" table
CREATE TABLE `session_interruptions` (`id` text NOT NULL, `session_id` text NOT NULL, `turn_id` text NOT NULL DEFAULT '', `restart_id` text NOT NULL DEFAULT '', `workspace_id` text NOT NULL, `profile_id` text NOT NULL, `interrupted_at` text NOT NULL, `state` text NOT NULL, `reason` text NOT NULL DEFAULT '', `question_id` text NOT NULL DEFAULT '', `claimed_by` text NOT NULL DEFAULT '', `input_id` text NOT NULL DEFAULT '', `retry_at` text NOT NULL DEFAULT '', `updated_at` text NOT NULL, PRIMARY KEY (`id`), CONSTRAINT `0` FOREIGN KEY (`profile_id`) REFERENCES `profiles` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT `1` FOREIGN KEY (`session_id`) REFERENCES `sessions` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (state IN ('unchecked','held','asking','needs_you','claimed','continued','closed')));
-- create index "session_interruptions_session_id_turn_id" to table: "session_interruptions"
CREATE UNIQUE INDEX `session_interruptions_session_id_turn_id` ON `session_interruptions` (`session_id`, `turn_id`);
-- create index "idx_session_interruptions_open" to table: "session_interruptions"
CREATE UNIQUE INDEX `idx_session_interruptions_open` ON `session_interruptions` (`session_id`) WHERE state NOT IN ('continued','closed');
-- create index "idx_session_interruptions_state" to table: "session_interruptions"
CREATE INDEX `idx_session_interruptions_state` ON `session_interruptions` (`state`, `updated_at`, `session_id`);
-- create "daemon_restarts" table
CREATE TABLE `daemon_restarts` (`id` text NOT NULL, `kind` text NOT NULL, `cause` text NOT NULL DEFAULT '', `from_version` text NOT NULL DEFAULT '', `to_version` text NOT NULL DEFAULT '', `stopped_at` text NOT NULL DEFAULT '', `ready_at` text NOT NULL DEFAULT '', `settled_at` text NOT NULL DEFAULT '', `last_seen_at` text NOT NULL, `live_terminals` integer NOT NULL DEFAULT 0, PRIMARY KEY (`id`), CHECK (kind IN ('planned','system','crash','operator_stop')), CHECK (cause IN ('','update','settings','cli','signal')));
-- create "daemon_restart_items" table
CREATE TABLE `daemon_restart_items` (`restart_id` text NOT NULL, `kind` text NOT NULL, `item_id` text NOT NULL, `session_id` text NOT NULL DEFAULT '', `workspace_id` text NOT NULL DEFAULT '', `profile_id` text NOT NULL, `outcome` text NOT NULL, `reason` text NOT NULL DEFAULT '', `updated_at` text NOT NULL, PRIMARY KEY (`restart_id`, `kind`, `item_id`), CONSTRAINT `0` FOREIGN KEY (`profile_id`) REFERENCES `profiles` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT `1` FOREIGN KEY (`restart_id`) REFERENCES `daemon_restarts` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (kind IN ('turn','terminal','question','permission','monitor','process')), CHECK (outcome IN ('continued','relaunched','reopened','ended','needs_you','pending')));
-- create index "idx_daemon_restart_items_session" to table: "daemon_restart_items"
CREATE INDEX `idx_daemon_restart_items_session` ON `daemon_restart_items` (`session_id`);
-- create "daemon_restart_notices" table
CREATE TABLE `daemon_restart_notices` (`profile_id` text NOT NULL, `restart_id` text NOT NULL, `notice_id` text NOT NULL DEFAULT '', PRIMARY KEY (`profile_id`, `restart_id`), CONSTRAINT `0` FOREIGN KEY (`restart_id`) REFERENCES `daemon_restarts` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT `1` FOREIGN KEY (`profile_id`) REFERENCES `profiles` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE);
-- create "terminal_records" table
CREATE TABLE `terminal_records` (`terminal_id` text NOT NULL, `run` integer NOT NULL, `workspace_id` text NOT NULL DEFAULT '', `profile_id` text NOT NULL, `session_id` text NOT NULL DEFAULT '', `home_session_id` text NOT NULL DEFAULT '', `worktree_id` text NOT NULL DEFAULT '', `mode` text NOT NULL, `title` text NOT NULL DEFAULT '', `shell` text NOT NULL DEFAULT '', `cols` integer NOT NULL DEFAULT 0, `rows` integer NOT NULL DEFAULT 0, `cwd` text NOT NULL DEFAULT '', `command` text NOT NULL DEFAULT '', `launch_json` text NOT NULL DEFAULT '', `not_runnable_reason` text NOT NULL DEFAULT '', `owner_kind` text NOT NULL, `owner_ref` text NOT NULL DEFAULT '', `instance_id` text NOT NULL, `state` text NOT NULL, `end_reason` text NOT NULL DEFAULT '', `pid` integer NOT NULL DEFAULT 0, `process_started_at` text NOT NULL DEFAULT '', `started_at` text NOT NULL DEFAULT '', `ended_at` text NOT NULL DEFAULT '', `seq_base` integer NOT NULL DEFAULT 0, `seq_limit` integer NOT NULL DEFAULT 0, `last_seq` integer NOT NULL DEFAULT 0, `output_tail` blob NULL, `output_state` text NOT NULL DEFAULT 'none', `output_run` integer NOT NULL DEFAULT 0, `restartable` integer NOT NULL DEFAULT 0, `ready_json` text NOT NULL DEFAULT '', `approved_digest` text NOT NULL DEFAULT '', `relaunch` text NOT NULL DEFAULT 'none', `relaunch_reason` text NOT NULL DEFAULT '', `relaunch_attempts` integer NOT NULL DEFAULT 0, `relaunch_first_at` text NOT NULL DEFAULT '', `lost_at` text NOT NULL DEFAULT '', PRIMARY KEY (`terminal_id`), CONSTRAINT `0` FOREIGN KEY (`profile_id`) REFERENCES `profiles` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (run > 0), CHECK (owner_kind IN ('operator','session','remote')), CHECK (state IN ('launching','live','ended')), CHECK (length(output_tail) <= 65536), CHECK (output_state IN ('none','saved','not_saved')), CHECK (restartable IN (0,1)), CHECK (relaunch IN ('none','pending','starting','ready','unconfirmed','stopped')));
-- create index "idx_terminal_records_workspace" to table: "terminal_records"
CREATE INDEX `idx_terminal_records_workspace` ON `terminal_records` (`workspace_id`, `profile_id`, `state`, `ended_at`);
-- create index "idx_terminal_records_session" to table: "terminal_records"
CREATE INDEX `idx_terminal_records_session` ON `terminal_records` (`session_id`, `state`);
-- create index "idx_terminal_records_home" to table: "terminal_records"
CREATE INDEX `idx_terminal_records_home` ON `terminal_records` (`home_session_id`);
-- create index "idx_terminal_records_instance" to table: "terminal_records"
CREATE INDEX `idx_terminal_records_instance` ON `terminal_records` (`instance_id`, `state`);
-- create index "idx_terminal_records_pending" to table: "terminal_records"
CREATE INDEX `idx_terminal_records_pending` ON `terminal_records` (`relaunch`) WHERE relaunch = 'pending';
-- create "session_restart_notes" table
CREATE TABLE `session_restart_notes` (`session_id` text NOT NULL, `restart_id` text NOT NULL, `items_json` text NOT NULL, `state` text NOT NULL, `turn_id` text NOT NULL DEFAULT '', `updated_at` text NOT NULL, PRIMARY KEY (`session_id`, `restart_id`), CONSTRAINT `0` FOREIGN KEY (`session_id`) REFERENCES `sessions` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (json_valid(items_json)), CHECK (state IN ('pending','attached','delivered')));
-- create "scheduled_restarts" table
CREATE TABLE `scheduled_restarts` (`id` text NOT NULL, `revision` integer NOT NULL, `action` text NOT NULL, `targets_json` text NOT NULL DEFAULT '[]', `requested_by` text NOT NULL, `requested_at` text NOT NULL, `ask_at` text NOT NULL, `immediate` integer NOT NULL DEFAULT 0, `operation_id` text NOT NULL DEFAULT '', `failure` text NOT NULL DEFAULT '', `state` text NOT NULL, PRIMARY KEY (`id`), CHECK (action IN ('restart','update')), CHECK (immediate IN (0,1)), CHECK (state IN ('waiting','asking','applying','applied','failed','canceled','superseded')));
-- create index "idx_scheduled_restarts_open" to table: "scheduled_restarts"
CREATE UNIQUE INDEX idx_scheduled_restarts_open ON scheduled_restarts((1))
    WHERE state IN ('waiting','asking','applying');
-- apply declarative trigger "restart_session_deleted" on table "sessions"
-- +goose StatementBegin
CREATE TRIGGER restart_session_deleted AFTER DELETE ON sessions
BEGIN
    DELETE FROM terminal_records WHERE session_id = OLD.id OR home_session_id = OLD.id;
    DELETE FROM daemon_restart_items WHERE session_id = OLD.id;
END;
-- +goose StatementEnd
-- apply declarative trigger "restart_workspace_deleted" on table "workspaces"
-- +goose StatementBegin
CREATE TRIGGER restart_workspace_deleted AFTER DELETE ON workspaces
BEGIN
    DELETE FROM terminal_records WHERE workspace_id = OLD.id;
    DELETE FROM daemon_restart_items WHERE workspace_id = OLD.id;
    DELETE FROM session_interruptions WHERE workspace_id = OLD.id;
END;
-- +goose StatementEnd
-- The upgrade reads only the catalog. A session read or the background pass checks the event log.
INSERT INTO session_interruptions (id, session_id, workspace_id, profile_id, interrupted_at, state, updated_at)
SELECT 'int-' || lower(hex(randomblob(16))), id, workspace_id, profile_id, updated_at, 'unchecked', updated_at
FROM sessions
WHERE archived_at IS NULL AND state = 'stopped'
  AND (stop_reason = 'shutdown' OR
       (stop_reason = 'user_canceled' AND trim(stop_actor) = 'daemon' AND trim(stop_detail) = 'daemon stopped by user'));
