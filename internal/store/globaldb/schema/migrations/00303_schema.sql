-- +goose Up
-- disable the enforcement of foreign-keys constraints
PRAGMA foreign_keys = off;
-- create "new_first_task_runs" table
CREATE TABLE `new_first_task_runs` (`id` text NULL, `profile_id` text NOT NULL, `workspace_id` text NULL, `task_id` text NOT NULL, `state` text NOT NULL, `provider` text NOT NULL, `model` text NOT NULL, `reads_json` text NOT NULL DEFAULT '[]', `result` text NOT NULL DEFAULT '', `failure_code` text NOT NULL DEFAULT '', `idempotency_key` text NOT NULL, `created_at` text NOT NULL, `finished_at` text NULL, PRIMARY KEY (`id`), CONSTRAINT `0` FOREIGN KEY (`workspace_id`) REFERENCES `workspaces` (`id`) ON UPDATE NO ACTION ON DELETE CASCADE, CONSTRAINT `1` FOREIGN KEY (`profile_id`) REFERENCES `profiles` (`id`) ON UPDATE NO ACTION ON DELETE NO ACTION, CHECK (state IN ('running', 'done', 'failed', 'interrupted', 'canceled')), CHECK (json_valid(reads_json) AND json_type(reads_json) = 'array'), CHECK (length(CAST(result AS BLOB)) <= 65536));
-- copy rows from old table "first_task_runs" to new temporary table "new_first_task_runs"
INSERT INTO `new_first_task_runs` (`id`, `profile_id`, `workspace_id`, `task_id`, `state`, `provider`, `model`, `reads_json`, `result`, `failure_code`, `idempotency_key`, `created_at`, `finished_at`) SELECT `id`, `profile_id`, `workspace_id`, `task_id`, `state`, `provider`, `model`, `reads_json`, `result`, `failure_code`, `idempotency_key`, `created_at`, `finished_at` FROM `first_task_runs`;
-- drop trigger "first_task_runs_profile_owner_active" before applying its declarative change
DROP TRIGGER IF EXISTS `first_task_runs_profile_owner_active`;
-- drop trigger "first_task_runs_profile_owner_immutable" before applying its declarative change
DROP TRIGGER IF EXISTS `first_task_runs_profile_owner_immutable`;
-- drop "first_task_runs" table after copying rows
DROP TABLE `first_task_runs`;
-- rename temporary table "new_first_task_runs" to "first_task_runs"
ALTER TABLE `new_first_task_runs` RENAME TO `first_task_runs`;
-- create index "first_task_runs_profile_id_idempotency_key" to table: "first_task_runs"
CREATE UNIQUE INDEX `first_task_runs_profile_id_idempotency_key` ON `first_task_runs` (`profile_id`, `idempotency_key`);
-- create index "first_task_running_profile" to table: "first_task_runs"
CREATE UNIQUE INDEX `first_task_running_profile` ON `first_task_runs` (`profile_id`) WHERE state = 'running';
-- enable back the enforcement of foreign-keys constraints
PRAGMA foreign_keys = on;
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
