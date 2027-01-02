-- +goose Up
-- create "notice_pushes" table
CREATE TABLE `notice_pushes` (`notice_id` text NULL, `collapse_id` text NOT NULL, `instance_id` text NOT NULL, `profile_id` text NOT NULL, `workspace_id` text NOT NULL, `session_id` text NOT NULL, `kind` text NOT NULL, `title` text NOT NULL, `body` text NOT NULL, `urgent` integer NOT NULL, `state` text NOT NULL DEFAULT 'waiting', `reason` text NOT NULL DEFAULT '', `event_id` text NOT NULL DEFAULT '', `recipients_json` text NOT NULL DEFAULT '{}', `created_at` integer NOT NULL, `claimed_at` integer NOT NULL DEFAULT 0, `updated_at` integer NOT NULL, PRIMARY KEY (`notice_id`), CONSTRAINT `0` FOREIGN KEY (`profile_id`) REFERENCES `profiles` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT `1` FOREIGN KEY (`instance_id`) REFERENCES `agent_instances` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (kind IN ('direct', 'report', 'card', 'summary')), CHECK (urgent IN (0, 1)), CHECK (state IN ('waiting', 'sending', 'sent', 'canceled')), CHECK (json_valid(recipients_json)));
-- create index "idx_notice_pushes_pending" to table: "notice_pushes"
CREATE INDEX `idx_notice_pushes_pending` ON `notice_pushes` (`profile_id`, `state`, `created_at`);
-- create index "idx_notice_pushes_instance" to table: "notice_pushes"
CREATE INDEX `idx_notice_pushes_instance` ON `notice_pushes` (`instance_id`, `collapse_id`);
