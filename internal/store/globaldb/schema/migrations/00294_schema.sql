-- +goose Up
-- disable the enforcement of foreign-keys constraints
PRAGMA foreign_keys = off;
-- create "new_automation_suggestions" table
CREATE TABLE `new_automation_suggestions` (`id` text NULL, `profile_id` text NOT NULL, `workspace_id` text NULL, `source` text NOT NULL, `dedup_key` text NOT NULL, `status` text NOT NULL, `payload` text NOT NULL, `created_at` text NOT NULL, `resolved_at` text NULL, `evidence_json` text NOT NULL DEFAULT '[]', `person_only` integer NOT NULL DEFAULT 0, PRIMARY KEY (`id`), CONSTRAINT `0` FOREIGN KEY (`workspace_id`) REFERENCES `workspaces` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT `1` FOREIGN KEY (`profile_id`) REFERENCES `profiles` (`id`) ON UPDATE NO ACTION ON DELETE NO ACTION, CHECK (source IN ('catalog', 'usage', 'integration')), CHECK (status IN ('pending', 'accepted', 'dismissed')), CHECK (json_valid(payload) AND json_type(payload) = 'object'), CHECK (json_valid(evidence_json) AND json_type(evidence_json) = 'array'), CHECK (person_only IN (0, 1)), CHECK (
			(status = 'pending' AND resolved_at IS NULL) OR
			(status IN ('accepted', 'dismissed') AND resolved_at IS NOT NULL)
		));
-- copy rows from old table "automation_suggestions" to new temporary table "new_automation_suggestions"
INSERT INTO `new_automation_suggestions` (`id`, `profile_id`, `workspace_id`, `source`, `dedup_key`, `status`, `payload`, `created_at`, `resolved_at`, `evidence_json`) SELECT `id`, `profile_id`, `workspace_id`, `source`, `dedup_key`, `status`, `payload`, `created_at`, `resolved_at`, `evidence_json` FROM `automation_suggestions`;
-- drop trigger "automation_suggestions_profile_owner_active" before applying its declarative change
DROP TRIGGER IF EXISTS `automation_suggestions_profile_owner_active`;
-- drop trigger "automation_suggestions_profile_owner_immutable" before applying its declarative change
DROP TRIGGER IF EXISTS `automation_suggestions_profile_owner_immutable`;
-- drop "automation_suggestions" table after copying rows
DROP TABLE `automation_suggestions`;
-- rename temporary table "new_automation_suggestions" to "automation_suggestions"
ALTER TABLE `new_automation_suggestions` RENAME TO `automation_suggestions`;
-- create index "idx_automation_suggestions_profile_workspace_status" to table: "automation_suggestions"
CREATE INDEX `idx_automation_suggestions_profile_workspace_status` ON `automation_suggestions` (`profile_id`, `workspace_id`, `status`, `created_at`, `id`);
-- create index "automation_suggestions_profile_workspace_dedup_key" to table: "automation_suggestions"
CREATE UNIQUE INDEX `automation_suggestions_profile_workspace_dedup_key` ON `automation_suggestions` (`profile_id`, `workspace_id`, `dedup_key`);
-- create "first_task_runs" table
CREATE TABLE `first_task_runs` (`id` text NULL, `profile_id` text NOT NULL, `workspace_id` text NOT NULL, `task_id` text NOT NULL, `state` text NOT NULL, `provider` text NOT NULL, `model` text NOT NULL, `reads_json` text NOT NULL DEFAULT '[]', `result` text NOT NULL DEFAULT '', `failure_code` text NOT NULL DEFAULT '', `idempotency_key` text NOT NULL, `created_at` text NOT NULL, `finished_at` text NULL, PRIMARY KEY (`id`), CONSTRAINT `0` FOREIGN KEY (`workspace_id`) REFERENCES `workspaces` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT `1` FOREIGN KEY (`profile_id`) REFERENCES `profiles` (`id`) ON UPDATE NO ACTION ON DELETE NO ACTION, CHECK (state IN ('running', 'done', 'failed', 'interrupted', 'canceled')), CHECK (json_valid(reads_json) AND json_type(reads_json) = 'array'), CHECK (length(CAST(result AS BLOB)) <= 65536));
-- create index "first_task_runs_profile_id_idempotency_key" to table: "first_task_runs"
CREATE UNIQUE INDEX `first_task_runs_profile_id_idempotency_key` ON `first_task_runs` (`profile_id`, `idempotency_key`);
-- create index "first_task_running_profile" to table: "first_task_runs"
CREATE UNIQUE INDEX `first_task_running_profile` ON `first_task_runs` (`profile_id`) WHERE state = 'running';
-- enable back the enforcement of foreign-keys constraints
PRAGMA foreign_keys = on;
-- apply declarative trigger "automation_suggestions_profile_owner_active" on table "automation_suggestions"
-- +goose StatementBegin
CREATE TRIGGER automation_suggestions_profile_owner_active BEFORE INSERT ON automation_suggestions BEGIN
	SELECT CASE WHEN NOT EXISTS (SELECT 1 FROM profiles WHERE id = NEW.profile_id AND state = 'active') THEN RAISE(ABORT, 'profile_archived') END;
	SELECT CASE WHEN EXISTS (SELECT 1 FROM profile_lifecycle_ops WHERE profile_id = NEW.profile_id AND status <> 'done') THEN RAISE(ABORT, 'profile_unavailable') END;
END;
-- +goose StatementEnd
-- apply declarative trigger "automation_suggestions_profile_owner_immutable" on table "automation_suggestions"
-- +goose StatementBegin
CREATE TRIGGER automation_suggestions_profile_owner_immutable BEFORE UPDATE OF profile_id ON automation_suggestions
WHEN NEW.profile_id <> OLD.profile_id BEGIN SELECT RAISE(ABORT, 'profile_owner_immutable'); END;
-- +goose StatementEnd
-- apply declarative trigger "first_task_runs_profile_owner_active" on table "first_task_runs"
-- +goose StatementBegin
CREATE TRIGGER first_task_runs_profile_owner_active BEFORE INSERT ON first_task_runs BEGIN
	SELECT CASE WHEN NOT EXISTS (SELECT 1 FROM profiles WHERE id = NEW.profile_id AND state = 'active') THEN RAISE(ABORT, 'profile_archived') END;
	SELECT CASE WHEN EXISTS (SELECT 1 FROM profile_lifecycle_ops WHERE profile_id = NEW.profile_id AND status <> 'done') THEN RAISE(ABORT, 'profile_unavailable') END;
END;
-- +goose StatementEnd
-- apply declarative trigger "first_task_runs_profile_owner_immutable" on table "first_task_runs"
-- +goose StatementBegin
CREATE TRIGGER first_task_runs_profile_owner_immutable BEFORE UPDATE OF profile_id ON first_task_runs
WHEN NEW.profile_id <> OLD.profile_id BEGIN SELECT RAISE(ABORT, 'profile_owner_immutable'); END;
-- +goose StatementEnd
