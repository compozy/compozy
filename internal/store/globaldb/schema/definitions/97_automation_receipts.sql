-- Store each handover in the transaction that records its proof.
CREATE TRIGGER automation_precheck_run_receipt
AFTER UPDATE OF status, metadata_json, loop_run_id ON automation_runs
WHEN NEW.job_id IS NOT NULL AND (NEW.status = 'completed' OR NEW.loop_run_id IS NOT NULL
    OR json_extract(NEW.metadata_json,'$.instance_event_id') <> '')
BEGIN
    UPDATE automation_prechecks SET pending_receipt = NEW.id
    WHERE owner_kind = 'job' AND owner_id = NEW.job_id AND pending_run_id = NEW.id;
END;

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

CREATE TRIGGER automation_precheck_commit
AFTER UPDATE OF pending_receipt ON automation_prechecks
WHEN NEW.owner_kind = 'job' AND NEW.pending_receipt <> '' AND NEW.pending_receipt = NEW.pending_run_id
BEGIN
    DELETE FROM automation_change_effects WHERE job_id = NEW.owner_id AND change_key = NEW.change_key;
    UPDATE automation_prechecks SET state = pending_state, pending_state = '', pending_items_json = '',
        pending_run_id = '', pending_receipt = '', change_key = ''
    WHERE owner_kind = 'job' AND owner_id = NEW.owner_id;
END;

CREATE TRIGGER automation_precheck_delete_job
AFTER DELETE ON automation_jobs
BEGIN
    DELETE FROM automation_change_effects WHERE job_id = OLD.id;
    DELETE FROM automation_prechecks WHERE owner_kind = 'job' AND owner_id = OLD.id;
    DELETE FROM automation_discarded_events WHERE job_id = OLD.id;
END;

CREATE TRIGGER automation_precheck_delete_trigger
AFTER DELETE ON automation_triggers
BEGIN
    DELETE FROM automation_prechecks WHERE owner_kind = 'trigger' AND owner_id = OLD.id;
    DELETE FROM automation_discarded_events WHERE trigger_id = OLD.id;
END;

CREATE TRIGGER automation_precheck_change_job
AFTER UPDATE OF precheck_json ON automation_jobs
WHEN OLD.precheck_json <> NEW.precheck_json
BEGIN
    DELETE FROM automation_change_effects WHERE job_id = OLD.id;
    DELETE FROM automation_prechecks WHERE owner_kind = 'job' AND owner_id = OLD.id;
END;

-- Canonical definitions live in the resource store even without a legacy automation row.
CREATE TRIGGER automation_precheck_delete_resource_job
AFTER DELETE ON resource_records WHEN OLD.kind = 'automation.job'
BEGIN
    DELETE FROM automation_change_effects WHERE job_id = OLD.id;
    DELETE FROM automation_prechecks WHERE owner_kind = 'job' AND owner_id = OLD.id;
    DELETE FROM automation_discarded_events WHERE job_id = OLD.id;
END;

CREATE TRIGGER automation_precheck_delete_resource_trigger
AFTER DELETE ON resource_records WHEN OLD.kind = 'automation.trigger'
BEGIN
    DELETE FROM automation_prechecks WHERE owner_kind = 'trigger' AND owner_id = OLD.id;
    DELETE FROM automation_discarded_events WHERE trigger_id = OLD.id;
END;

CREATE TRIGGER automation_precheck_change_resource_job
AFTER UPDATE OF spec_json ON resource_records
WHEN OLD.kind = 'automation.job'
  AND json_extract(OLD.spec_json, '$.precheck') IS NOT json_extract(NEW.spec_json, '$.precheck')
BEGIN
    DELETE FROM automation_change_effects WHERE job_id = OLD.id;
    DELETE FROM automation_prechecks WHERE owner_kind = 'job' AND owner_id = OLD.id;
END;
