-- +goose Up
-- disable the enforcement of foreign-keys constraints
PRAGMA foreign_keys = off;
-- create "new_turn_checks" table
CREATE TABLE `new_turn_checks` (`origin_session_id` text NOT NULL, `request_id` text NOT NULL, `state` text NOT NULL, `correction_session_id` text NULL, `correction_message_id` text NOT NULL DEFAULT '', `checked_turn_id` text NOT NULL, `published_at` integer NOT NULL DEFAULT 0, `updated_at` integer NOT NULL, `gap` text NOT NULL DEFAULT '', `next_action` text NOT NULL DEFAULT '', `evidence_json` text NOT NULL DEFAULT '[]', PRIMARY KEY (`origin_session_id`, `request_id`), CONSTRAINT `0` FOREIGN KEY (`correction_session_id`) REFERENCES `sessions` (`id`) ON UPDATE NO ACTION ON DELETE SET NULL, CONSTRAINT `1` FOREIGN KEY (`origin_session_id`) REFERENCES `sessions` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (state IN (
        'checking', 'due', 'queued', 'unchecked', 'blocked', 'waiting', 'done', 'needs_you', 'superseded'
    )), CHECK (json_valid(evidence_json)));
-- copy rows from old table "turn_checks" to new temporary table "new_turn_checks"
INSERT INTO `new_turn_checks` (`origin_session_id`, `request_id`, `state`, `correction_session_id`, `correction_message_id`, `checked_turn_id`, `published_at`, `updated_at`) SELECT `origin_session_id`, `request_id`, `state`, `correction_session_id`, `correction_message_id`, `checked_turn_id`, `published_at`, `updated_at` FROM `turn_checks`;
-- drop "turn_checks" table after copying rows
DROP TABLE `turn_checks`;
-- rename temporary table "new_turn_checks" to "turn_checks"
ALTER TABLE `new_turn_checks` RENAME TO `turn_checks`;
-- enable back the enforcement of foreign-keys constraints
PRAGMA foreign_keys = on;
