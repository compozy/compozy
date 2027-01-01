-- +goose Up
-- disable the enforcement of foreign-keys constraints
PRAGMA foreign_keys = off;
-- create "new_agent_follow_ups" table
CREATE TABLE `new_agent_follow_ups` (`id` text NOT NULL, `instance_id` text NOT NULL, `origin` text NOT NULL, `kind` text NOT NULL, `owner` text NOT NULL, `title` text NOT NULL, `quote` text NULL, `quote_digest` text NULL, `due_at` integer NULL, `due_date_only` integer NOT NULL DEFAULT 0, `timezone` text NOT NULL DEFAULT '', `person` text NOT NULL DEFAULT '', `subject` text NOT NULL DEFAULT '', `source_tool` text NOT NULL DEFAULT '', `source_account` text NOT NULL DEFAULT '', `source_ref` text NOT NULL DEFAULT '', `source_session_id` text NULL, `source_turn_id` text NULL, `evidence_after` integer NULL, `source_anchor` text NOT NULL DEFAULT '', `state` text NOT NULL DEFAULT 'open', `snoozed_until` integer NULL, `deadline_generation` integer NOT NULL DEFAULT 1, `nudged_generation` integer NOT NULL DEFAULT 0, `last_check_at` integer NULL, `last_check_error` text NOT NULL DEFAULT '', `closed_reason` text NOT NULL DEFAULT '', `closed_at` integer NULL, `expects` text NOT NULL DEFAULT 'reply', `answer_message_id` text NOT NULL DEFAULT '', `answer_text` text NOT NULL DEFAULT '', `answer_at` integer NULL, `answer_verdict` text NOT NULL DEFAULT '', `name_required_until` integer NULL, PRIMARY KEY (`id`), CONSTRAINT `0` FOREIGN KEY (`instance_id`) REFERENCES `agent_instances` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (origin IN ('conversation', 'manual')), CHECK (kind IN ('commitment', 'reply')), CHECK (owner IN ('agent', 'person', 'third_party')), CHECK (due_date_only IN (0, 1)), CHECK (state IN ('open', 'snoozed', 'done', 'dismissed')), CHECK (expects IN ('reply', 'approval', 'item')), CHECK ((origin = 'manual' AND quote IS NULL AND quote_digest IS NULL)
        OR (origin = 'conversation' AND quote IS NOT NULL AND quote <> ''
            AND quote_digest IS NOT NULL AND quote_digest <> ''
            AND source_session_id IS NOT NULL AND source_session_id <> ''
            AND source_turn_id IS NOT NULL AND source_turn_id <> '')));
-- copy rows from old table "agent_follow_ups" to new temporary table "new_agent_follow_ups"
INSERT INTO `new_agent_follow_ups` (`id`, `instance_id`, `origin`, `kind`, `owner`, `title`, `quote`, `quote_digest`, `due_at`, `due_date_only`, `timezone`, `person`, `subject`, `source_tool`, `source_account`, `source_ref`, `source_session_id`, `source_turn_id`, `evidence_after`, `source_anchor`, `state`, `snoozed_until`, `deadline_generation`, `nudged_generation`, `last_check_at`, `last_check_error`, `closed_reason`, `closed_at`) SELECT `id`, `instance_id`, `origin`, `kind`, `owner`, `title`, `quote`, `quote_digest`, `due_at`, `due_date_only`, `timezone`, `person`, `subject`, `source_tool`, `source_account`, `source_ref`, `source_session_id`, `source_turn_id`, `evidence_after`, `source_anchor`, `state`, `snoozed_until`, `deadline_generation`, `nudged_generation`, `last_check_at`, `last_check_error`, `closed_reason`, `closed_at` FROM `agent_follow_ups`;
-- drop "agent_follow_ups" table after copying rows
DROP TABLE `agent_follow_ups`;
-- rename temporary table "new_agent_follow_ups" to "agent_follow_ups"
ALTER TABLE `new_agent_follow_ups` RENAME TO `agent_follow_ups`;
-- create index "idx_agent_follow_ups_source" to table: "agent_follow_ups"
CREATE UNIQUE INDEX `idx_agent_follow_ups_source` ON `agent_follow_ups` (`source_session_id`, `source_turn_id`, `quote_digest`) WHERE origin = 'conversation';
-- create index "idx_agent_follow_ups_due" to table: "agent_follow_ups"
CREATE INDEX `idx_agent_follow_ups_due` ON `agent_follow_ups` (`instance_id`, `state`, `due_at`);
-- enable back the enforcement of foreign-keys constraints
PRAGMA foreign_keys = on;
