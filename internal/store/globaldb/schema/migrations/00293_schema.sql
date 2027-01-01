-- +goose Up
-- add column "spend_instance_id" to table: "deleted_session_budget_lineage"
ALTER TABLE `deleted_session_budget_lineage` ADD COLUMN `spend_instance_id` text NOT NULL DEFAULT '';
-- create index "idx_deleted_session_budget_lineage_spend" to table: "deleted_session_budget_lineage"
CREATE INDEX `idx_deleted_session_budget_lineage_spend` ON `deleted_session_budget_lineage` (`spend_instance_id`, `profile_id`) WHERE spend_instance_id <> '';
-- add column "spend_instance_id" to table: "sessions"
ALTER TABLE `sessions` ADD COLUMN `spend_instance_id` text NOT NULL DEFAULT '';
-- create index "idx_sessions_spend_instance" to table: "sessions"
CREATE INDEX `idx_sessions_spend_instance` ON `sessions` (`spend_instance_id`, `profile_id`) WHERE spend_instance_id <> '';
-- drop trigger "preserve_deleted_session_budget_lineage" before applying its declarative change
DROP TRIGGER IF EXISTS `preserve_deleted_session_budget_lineage`;
-- apply declarative trigger "preserve_deleted_session_budget_lineage" on table "sessions"
-- +goose StatementBegin
CREATE TRIGGER preserve_deleted_session_budget_lineage
BEFORE DELETE ON sessions
WHEN EXISTS (
    SELECT 1 FROM sessions child WHERE child.parent_session_id = OLD.id
      AND child.profile_id = OLD.profile_id
      AND child.lineage_kind NOT IN ('continue', 'fork', 'provenance', 'side')
)
OR EXISTS (
    SELECT 1 FROM deleted_session_budget_lineage child WHERE child.parent_session_id = OLD.id
      AND child.profile_id = OLD.profile_id
      AND child.lineage_kind NOT IN ('continue', 'fork', 'provenance', 'side')
)
BEGIN
    INSERT INTO deleted_session_budget_lineage(id, profile_id, parent_session_id, instance_id, lineage_kind, spend_instance_id)
    VALUES (OLD.id, OLD.profile_id, OLD.parent_session_id, OLD.instance_id, OLD.lineage_kind, OLD.spend_instance_id)
    ON CONFLICT(id) DO UPDATE SET profile_id = excluded.profile_id,
        parent_session_id = excluded.parent_session_id, instance_id = excluded.instance_id,
        lineage_kind = excluded.lineage_kind, spend_instance_id = excluded.spend_instance_id;
END;
-- +goose StatementEnd
