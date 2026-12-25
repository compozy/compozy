-- +goose Up
-- create "session_checkpoints" table
CREATE TABLE `session_checkpoints` (`message_id` text NULL, `turn_id` text NOT NULL, `sequence` integer NOT NULL, `checkout_root` text NOT NULL DEFAULT '', `head_sha` text NOT NULL DEFAULT '', `baseline_tree_oid` text NOT NULL DEFAULT '', `baseline_ref` text NOT NULL DEFAULT '', `after_tree_oid` text NOT NULL DEFAULT '', `after_ref` text NOT NULL DEFAULT '', `file_state` text NOT NULL DEFAULT 'unavailable', `unavailable_reason` text NOT NULL DEFAULT '', `skipped_paths_json` text NOT NULL DEFAULT '[]', `baseline_ignore_rules_json` text NOT NULL DEFAULT '[]', `files_changed` integer NOT NULL DEFAULT 0, `insertions` integer NOT NULL DEFAULT 0, `deletions` integer NOT NULL DEFAULT 0, `changed_files_json` text NOT NULL DEFAULT '[]', `rewound` integer NOT NULL DEFAULT 0, `created_at` text NOT NULL, `updated_at` text NOT NULL, PRIMARY KEY (`message_id`), CHECK (file_state IN ('ready', 'unavailable', 'failed', 'pruned')), CHECK (json_valid(skipped_paths_json)), CHECK (json_valid(baseline_ignore_rules_json)), CHECK (files_changed >= 0), CHECK (insertions >= 0), CHECK (deletions >= 0), CHECK (json_valid(changed_files_json)), CHECK (rewound IN (0, 1)));
-- create index "idx_session_checkpoints_active_sequence" to table: "session_checkpoints"
CREATE INDEX `idx_session_checkpoints_active_sequence` ON `session_checkpoints` (`sequence` DESC) WHERE rewound = 0;

ALTER TABLE conversation_rewind_receipts
    ADD COLUMN files_restored INTEGER NOT NULL DEFAULT 0 CHECK(files_restored IN (0, 1));
ALTER TABLE conversation_rewind_receipts
    ADD COLUMN restore_plan_digest TEXT NOT NULL DEFAULT '';
ALTER TABLE conversation_rewind_receipts
    ADD COLUMN restored_files_json TEXT NOT NULL DEFAULT '[]' CHECK(json_valid(restored_files_json));
