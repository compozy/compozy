-- +goose Up
-- disable the enforcement of foreign-keys constraints
PRAGMA foreign_keys = off;
-- create "new_session_pending_interactions" table
CREATE TABLE `new_session_pending_interactions` (`interaction_id` text NULL, `session_id` text NOT NULL, `kind` text NOT NULL, `provider_request_id` text NOT NULL, `turn_id` text NOT NULL DEFAULT '', `title` text NOT NULL DEFAULT '', `payload_json` text NOT NULL DEFAULT '{}', `status` text NOT NULL, `created_at` text NOT NULL, `resolved_at` text NULL, `resolution` text NOT NULL DEFAULT '', `resolved_by` text NOT NULL DEFAULT '', `expires_at` text NULL, PRIMARY KEY (`interaction_id`), CONSTRAINT `0` FOREIGN KEY (`session_id`) REFERENCES `sessions` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CHECK (length(trim(interaction_id)) > 0), CHECK (kind IN ('permission', 'clarify')), CHECK (length(trim(provider_request_id)) > 0), CHECK (length(CAST(title AS BLOB)) <= 200), CHECK (json_valid(payload_json) AND length(CAST(payload_json AS BLOB)) <= CASE
				WHEN kind = 'clarify' AND status = 'resolved' THEN 1048576
				WHEN kind = 'clarify' THEN 524288
				ELSE 4096 END), CHECK (status IN ('pending', 'orphaned', 'resolved', 'timed_out', 'canceled')), CHECK (length(CAST(resolution AS BLOB)) <= 240));
-- copy rows from old table "session_pending_interactions" to new temporary table "new_session_pending_interactions"
INSERT INTO `new_session_pending_interactions` (`interaction_id`, `session_id`, `kind`, `provider_request_id`, `turn_id`, `title`, `payload_json`, `status`, `created_at`, `resolved_at`, `resolution`, `resolved_by`, `expires_at`) SELECT `interaction_id`, `session_id`, `kind`, `provider_request_id`, `turn_id`, `title`, `payload_json`, `status`, `created_at`, `resolved_at`, `resolution`, `resolved_by`, `expires_at` FROM `session_pending_interactions`;
-- drop "session_pending_interactions" table after copying rows
DROP TABLE `session_pending_interactions`;
-- rename temporary table "new_session_pending_interactions" to "session_pending_interactions"
ALTER TABLE `new_session_pending_interactions` RENAME TO `session_pending_interactions`;
-- create index "idx_session_pending_interactions_session_status" to table: "session_pending_interactions"
CREATE INDEX `idx_session_pending_interactions_session_status` ON `session_pending_interactions` (`session_id`, `status`, `created_at`, `interaction_id`);
-- create index "uq_session_pending_interactions_active_provider_request" to table: "session_pending_interactions"
CREATE UNIQUE INDEX `uq_session_pending_interactions_active_provider_request` ON `session_pending_interactions` (`session_id`, `kind`, `provider_request_id`) WHERE status IN ('pending', 'orphaned');
-- enable back the enforcement of foreign-keys constraints
PRAGMA foreign_keys = on;
