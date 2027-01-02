-- +goose Up
-- add column "placement_json" to table: "session_subagents"
ALTER TABLE `session_subagents` ADD COLUMN `placement_json` text NOT NULL DEFAULT '';
-- add column "remote_json" to table: "session_subagents"
ALTER TABLE `session_subagents` ADD COLUMN `remote_json` text NOT NULL DEFAULT '';
-- create "session_subagent_remotes" table
CREATE TABLE `session_subagent_remotes` (`delegation_id` text NOT NULL, `subagent_id` text NOT NULL, `attached` integer NOT NULL DEFAULT 1, `computer_id` text NOT NULL, `attempt` integer NOT NULL DEFAULT 0, `phase` text NOT NULL, `grant_json` text NOT NULL DEFAULT '', `request_json` text NOT NULL DEFAULT '', `bundle_json` text NOT NULL DEFAULT '', `attempts_json` text NOT NULL DEFAULT '', `start_sent_at` text NOT NULL DEFAULT '', `revision` integer NOT NULL DEFAULT 0, `cancel_requested_at` text NOT NULL DEFAULT '', `cancel_reason` text NOT NULL DEFAULT '', `last_contact_at` text NOT NULL, `return_json` text NOT NULL DEFAULT '', `created_at` text NOT NULL, `updated_at` text NOT NULL, PRIMARY KEY (`delegation_id`), CHECK (attached IN (0,1)), CHECK (phase IN ('admitting','sending','starting','running','returning','closed')));
-- create index "idx_subagent_remote_owner" to table: "session_subagent_remotes"
CREATE UNIQUE INDEX `idx_subagent_remote_owner` ON `session_subagent_remotes` (`subagent_id`) WHERE attached = 1;
-- create index "idx_subagent_remote_poll" to table: "session_subagent_remotes"
CREATE INDEX `idx_subagent_remote_poll` ON `session_subagent_remotes` (`computer_id`, `phase`) WHERE phase <> 'closed';
-- create "remote_delegations" table
CREATE TABLE `remote_delegations` (`source_computer_id` text NOT NULL, `delegation_id` text NOT NULL, `request_digest` text NOT NULL, `phase` text NOT NULL, `request_json` text NOT NULL DEFAULT '', `progress_json` text NOT NULL DEFAULT '', `session_id` text NOT NULL DEFAULT '', `workspace_id` text NOT NULL DEFAULT '', `worktree_id` text NOT NULL DEFAULT '', `manifest_json` text NOT NULL DEFAULT '', `parts_json` text NOT NULL DEFAULT '', `prepared_json` text NOT NULL DEFAULT '', `reserved_until` text NOT NULL DEFAULT '', `cancel_requested_at` text NOT NULL DEFAULT '', `revision` integer NOT NULL DEFAULT 0, `state_json` text NOT NULL DEFAULT '', `result_json` text NOT NULL DEFAULT '', `last_seen_at` text NOT NULL, `source_unlinked_at` text NOT NULL DEFAULT '', `created_at` text NOT NULL, `updated_at` text NOT NULL, PRIMARY KEY (`source_computer_id`, `delegation_id`), CHECK (phase IN ('reserved','received','starting','running','settled','closed')));
-- create index "idx_remote_delegations_seen" to table: "remote_delegations"
CREATE INDEX `idx_remote_delegations_seen` ON `remote_delegations` (`phase`, `last_seen_at`);
-- apply declarative trigger "detach_remote_subagent" on table "session_subagents"
-- +goose StatementBegin
CREATE TRIGGER detach_remote_subagent BEFORE DELETE ON session_subagents
BEGIN
 UPDATE session_subagent_remotes SET attached = 0,
  cancel_requested_at = CASE WHEN cancel_requested_at = '' AND phase <> 'closed'
   THEN strftime('%Y-%m-%dT%H:%M:%fZ','now') ELSE cancel_requested_at END
 WHERE subagent_id = OLD.id AND attached = 1;
END;
-- +goose StatementEnd
