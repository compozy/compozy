-- +goose Up
-- apply declarative trigger "automation_precheck_change_resource_job" on table "resource_records"
-- +goose StatementBegin
CREATE TRIGGER automation_precheck_change_resource_job
AFTER UPDATE OF spec_json ON resource_records
WHEN OLD.kind = 'automation.job'
  AND json_extract(OLD.spec_json, '$.precheck') IS NOT json_extract(NEW.spec_json, '$.precheck')
BEGIN
    DELETE FROM automation_change_effects WHERE job_id = OLD.id;
    DELETE FROM automation_prechecks WHERE owner_kind = 'job' AND owner_id = OLD.id;
END;
-- +goose StatementEnd
-- apply declarative trigger "automation_precheck_delete_resource_job" on table "resource_records"
-- +goose StatementBegin
CREATE TRIGGER automation_precheck_delete_resource_job
AFTER DELETE ON resource_records WHEN OLD.kind = 'automation.job'
BEGIN
    DELETE FROM automation_change_effects WHERE job_id = OLD.id;
    DELETE FROM automation_prechecks WHERE owner_kind = 'job' AND owner_id = OLD.id;
    DELETE FROM automation_discarded_events WHERE job_id = OLD.id;
END;
-- +goose StatementEnd
-- apply declarative trigger "automation_precheck_delete_resource_trigger" on table "resource_records"
-- +goose StatementBegin
CREATE TRIGGER automation_precheck_delete_resource_trigger
AFTER DELETE ON resource_records WHEN OLD.kind = 'automation.trigger'
BEGIN
    DELETE FROM automation_prechecks WHERE owner_kind = 'trigger' AND owner_id = OLD.id;
    DELETE FROM automation_discarded_events WHERE trigger_id = OLD.id;
END;
-- +goose StatementEnd
