-- +goose Up
-- disable the enforcement of foreign-keys constraints
PRAGMA foreign_keys = off;
-- create "new_checkout_rewind_recovery" table
CREATE TABLE `new_checkout_rewind_recovery` (`idempotency_key` text NOT NULL, `session_id` text NOT NULL, `workspace_id` text NOT NULL, `profile` text NOT NULL, `request_hash` text NOT NULL, `checkout_root` text NOT NULL, `checkout_identity` text NOT NULL DEFAULT '', `source_message_id` text NOT NULL DEFAULT '', `created_directories_json` text NOT NULL DEFAULT '[]', `baseline_tree_oid` text NOT NULL, `pre_restore_tree_oid` text NOT NULL, `safety_ref` text NOT NULL, `planned_paths_json` text NOT NULL DEFAULT '[]', `applied_paths_json` text NOT NULL DEFAULT '[]', `pending_path` text NOT NULL DEFAULT '', `phase` text NOT NULL, `last_error` text NOT NULL DEFAULT '', `release_pending` integer NOT NULL DEFAULT 0, `created_at` text NOT NULL, `updated_at` text NOT NULL, PRIMARY KEY (`idempotency_key`, `session_id`), CHECK (json_valid(created_directories_json)), CHECK (json_valid(planned_paths_json)), CHECK (json_valid(applied_paths_json)), CHECK (phase IN ('prepared', 'files_restored', 'committed', 'rolled_back', 'recovery_incomplete')), CHECK (release_pending IN (0, 1)));
-- copy rows from old table "checkout_rewind_recovery" to new temporary table "new_checkout_rewind_recovery"
INSERT INTO `new_checkout_rewind_recovery` (`idempotency_key`, `session_id`, `workspace_id`, `profile`, `request_hash`, `checkout_root`, `checkout_identity`, `source_message_id`, `created_directories_json`, `baseline_tree_oid`, `pre_restore_tree_oid`, `safety_ref`, `planned_paths_json`, `applied_paths_json`, `pending_path`, `phase`, `last_error`, `release_pending`, `created_at`, `updated_at`) SELECT `idempotency_key`, `session_id`, `workspace_id`, `profile`, `request_hash`, `checkout_root`, `checkout_identity`, `source_message_id`, `created_directories_json`, `baseline_tree_oid`, `pre_restore_tree_oid`, `safety_ref`, `planned_paths_json`, `applied_paths_json`, `pending_path`, `phase`, `last_error`, `release_pending`, `created_at`, `updated_at` FROM `checkout_rewind_recovery`;
-- drop "checkout_rewind_recovery" table after copying rows
DROP TABLE `checkout_rewind_recovery`;
-- rename temporary table "new_checkout_rewind_recovery" to "checkout_rewind_recovery"
ALTER TABLE `new_checkout_rewind_recovery` RENAME TO `checkout_rewind_recovery`;
-- create index "idx_checkout_rewind_recovery_unresolved" to table: "checkout_rewind_recovery"
CREATE INDEX `idx_checkout_rewind_recovery_unresolved` ON `checkout_rewind_recovery` (`checkout_root`) WHERE phase NOT IN ('committed', 'rolled_back');
-- enable back the enforcement of foreign-keys constraints
PRAGMA foreign_keys = on;
