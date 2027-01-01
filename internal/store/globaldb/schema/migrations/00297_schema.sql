-- +goose Up
-- drop trigger "automation_precheck_loop_receipt" before applying its declarative change
DROP TRIGGER IF EXISTS `automation_precheck_loop_receipt`;
-- apply declarative trigger "automation_precheck_loop_receipt" on table "loop_runs"
-- +goose StatementBegin
CREATE TRIGGER automation_precheck_loop_receipt
AFTER INSERT ON loop_runs
WHEN json_extract(NEW.start_metadata_json,'$.automation_run_id') IS NOT NULL
BEGIN
    UPDATE automation_runs SET loop_run_id = NEW.id
    WHERE id = json_extract(NEW.start_metadata_json,'$.automation_run_id')
      AND profile_id = NEW.profile_id AND status IN ('scheduled','running')
      AND loop_run_id IS NULL AND ((trigger_id IS NOT NULL AND fire_id LIKE 'source:%') OR EXISTS (
          SELECT 1 FROM automation_prechecks p WHERE p.pending_run_id = automation_runs.id
          AND p.owner_kind = 'job' AND p.owner_id = automation_runs.job_id
      ));
END;
-- +goose StatementEnd
-- apply declarative trigger "automation_precheck_change_job" on table "automation_jobs"
-- +goose StatementBegin
CREATE TRIGGER automation_precheck_change_job
AFTER UPDATE OF precheck_json ON automation_jobs
WHEN OLD.precheck_json <> NEW.precheck_json
BEGIN
    DELETE FROM automation_change_effects WHERE job_id = OLD.id;
    DELETE FROM automation_prechecks WHERE owner_kind = 'job' AND owner_id = OLD.id;
END;
-- +goose StatementEnd
