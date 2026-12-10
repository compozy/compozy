-- +goose Up
-- disable the enforcement of foreign-keys constraints
PRAGMA foreign_keys = off;
-- create "new_loop_node_waits" table
CREATE TABLE `new_loop_node_waits` (`loop_run_id` text NOT NULL, `generation` integer NOT NULL, `node_id` text NOT NULL, `item_index` integer NOT NULL DEFAULT 0, `kind` text NOT NULL, `resume_at` timestamp NULL, `next_escalation_at` timestamp NULL, `escalation_cursor` integer NOT NULL DEFAULT 0, `claim_state` text NOT NULL DEFAULT 'waiting', `claimed_by_kind` text NULL, `claimed_by_id` text NULL, `claimed_at` timestamp NULL, `admission_failures` integer NOT NULL DEFAULT 0, `expect_json` text NULL, `ahead_payload_json` text NULL, `monitor_spec_json` text NULL, `issued_epoch` integer NOT NULL DEFAULT 0, `created_at` timestamp NOT NULL, PRIMARY KEY (`loop_run_id`, `generation`, `node_id`, `item_index`), CONSTRAINT `0` FOREIGN KEY (`loop_run_id`) REFERENCES `loop_runs` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (generation >= 1), CHECK (kind IN ('timer','event','approval_escalation','request','monitor')), CHECK (claim_state IN (
		'waiting','claimed','resumed','intervention_required'
	)), CHECK (expect_json IS NULL OR json_valid(expect_json)), CHECK (ahead_payload_json IS NULL OR json_valid(ahead_payload_json)), CHECK (monitor_spec_json IS NULL OR json_valid(monitor_spec_json)));
-- copy rows from old table "loop_node_waits" to new temporary table "new_loop_node_waits"
INSERT INTO `new_loop_node_waits` (`loop_run_id`, `generation`, `node_id`, `item_index`, `kind`, `resume_at`, `next_escalation_at`, `escalation_cursor`, `claim_state`, `claimed_by_kind`, `claimed_by_id`, `claimed_at`, `admission_failures`, `expect_json`, `ahead_payload_json`, `issued_epoch`, `created_at`) SELECT `loop_run_id`, `generation`, `node_id`, `item_index`, `kind`, `resume_at`, `next_escalation_at`, `escalation_cursor`, `claim_state`, `claimed_by_kind`, `claimed_by_id`, `claimed_at`, `admission_failures`, `expect_json`, `ahead_payload_json`, `issued_epoch`, `created_at` FROM `loop_node_waits`;
-- drop "loop_node_waits" table after copying rows
DROP TABLE `loop_node_waits`;
-- rename temporary table "new_loop_node_waits" to "loop_node_waits"
ALTER TABLE `new_loop_node_waits` RENAME TO `loop_node_waits`;
-- create index "idx_loop_node_waits_due" to table: "loop_node_waits"
CREATE INDEX `idx_loop_node_waits_due` ON `loop_node_waits` (`resume_at`) WHERE claim_state = 'waiting' AND resume_at IS NOT NULL;
-- create index "idx_loop_node_waits_ladder" to table: "loop_node_waits"
CREATE INDEX `idx_loop_node_waits_ladder` ON `loop_node_waits` (`next_escalation_at`) WHERE claim_state = 'waiting' AND next_escalation_at IS NOT NULL;
-- create index "idx_loop_node_waits_state" to table: "loop_node_waits"
CREATE INDEX `idx_loop_node_waits_state` ON `loop_node_waits` (`claim_state`);
-- enable back the enforcement of foreign-keys constraints
PRAGMA foreign_keys = on;
