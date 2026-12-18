-- +goose Up
-- create "checkout_rewind_recovery" table
CREATE TABLE `checkout_rewind_recovery` (`idempotency_key` text NULL, `session_id` text NOT NULL, `workspace_id` text NOT NULL, `profile` text NOT NULL, `request_hash` text NOT NULL, `checkout_root` text NOT NULL, `baseline_tree_oid` text NOT NULL, `pre_restore_tree_oid` text NOT NULL, `safety_ref` text NOT NULL, `planned_paths_json` text NOT NULL DEFAULT '[]', `applied_paths_json` text NOT NULL DEFAULT '[]', `pending_path` text NOT NULL DEFAULT '', `phase` text NOT NULL, `last_error` text NOT NULL DEFAULT '', `release_pending` integer NOT NULL DEFAULT 0, `created_at` text NOT NULL, `updated_at` text NOT NULL, PRIMARY KEY (`idempotency_key`), CHECK (json_valid(planned_paths_json)), CHECK (json_valid(applied_paths_json)), CHECK (phase IN ('prepared', 'files_restored', 'committed', 'rolled_back', 'recovery_incomplete')), CHECK (release_pending IN (0, 1)));
-- create index "idx_checkout_rewind_recovery_unresolved" to table: "checkout_rewind_recovery"
CREATE INDEX `idx_checkout_rewind_recovery_unresolved` ON `checkout_rewind_recovery` (`checkout_root`) WHERE phase NOT IN ('committed', 'rolled_back');
-- create "session_checkout_activity" table
CREATE TABLE `session_checkout_activity` (`session_id` text NOT NULL, `checkout_root` text NOT NULL, `last_turn_at` text NOT NULL, `last_write_at` text NOT NULL DEFAULT '', `read_only_proven` integer NOT NULL DEFAULT 0, PRIMARY KEY (`session_id`, `checkout_root`), CHECK (read_only_proven IN (0, 1)));
-- create "session_checkout_writers" table
CREATE TABLE `session_checkout_writers` (`writer_id` text NOT NULL, `session_id` text NOT NULL, `checkout_root` text NOT NULL, PRIMARY KEY (`writer_id`));
-- create index "idx_session_checkout_writers_owner" to table: "session_checkout_writers"
CREATE INDEX `idx_session_checkout_writers_owner` ON `session_checkout_writers` (`session_id`, `checkout_root`);
