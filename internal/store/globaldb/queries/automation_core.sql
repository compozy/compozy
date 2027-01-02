-- name: GetAutomationTriggerByWebhookID :one
SELECT grant_ceiling, id, profile_id, scope, name, agent_name, workspace_id, prompt, event, filter, filter_rules_json, template_id, template_config_json,
       enabled, retry, fire_limit, source, webhook_id, endpoint_slug,
       webhook_secret_ref, target_kind, target_instance_scope, loop_workspace_id, loop_name,
	   loop_inputs, loop_input_mapping, loop_input_command, created_at, updated_at
FROM automation_triggers WHERE webhook_id = sqlc.arg(webhook_id);

-- name: InsertAutomationRun :exec
INSERT INTO automation_runs (
  workspace_id, attribution,
  id, profile_id, job_id, trigger_id, session_id, task_id, task_run_id, fire_id,
  status, attempt, scheduled_at, started_at, ended_at, error,
	delivery_error, delivery_error_at, loop_run_id, metadata_json
) VALUES (
  sqlc.narg(workspace_id), sqlc.arg(attribution),
  sqlc.arg(id), sqlc.narg(profile_id), sqlc.narg(job_id), sqlc.narg(trigger_id), sqlc.narg(session_id),
  sqlc.narg(task_id), sqlc.narg(task_run_id), sqlc.narg(fire_id), sqlc.arg(status),
  sqlc.arg(attempt), sqlc.narg(scheduled_at), sqlc.narg(started_at), sqlc.narg(ended_at),
  sqlc.narg(error), sqlc.narg(delivery_error), sqlc.narg(delivery_error_at),
	sqlc.narg(loop_run_id), sqlc.arg(metadata_json)
);

-- name: UpdateAutomationRun :execrows
UPDATE automation_runs SET
  job_id = sqlc.narg(job_id), trigger_id = sqlc.narg(trigger_id),
  session_id = sqlc.narg(session_id), task_id = sqlc.narg(task_id),
  task_run_id = sqlc.narg(task_run_id), fire_id = sqlc.narg(fire_id),
  status = sqlc.arg(status), attempt = sqlc.arg(attempt),
  scheduled_at = sqlc.narg(scheduled_at), started_at = sqlc.narg(started_at),
  ended_at = sqlc.narg(ended_at), error = sqlc.narg(error),
  delivery_error = sqlc.narg(delivery_error), delivery_error_at = sqlc.narg(delivery_error_at),
	loop_run_id = sqlc.narg(loop_run_id), metadata_json = CASE
      WHEN json_extract(metadata_json, '$.action_state') IS NOT NULL THEN
        json_patch(CAST(sqlc.arg(metadata_json) AS TEXT), json_object(
          'action_state', json_extract(metadata_json, '$.action_state'),
          'action_reason', json_extract(metadata_json, '$.action_reason')))
      ELSE sqlc.arg(metadata_json) END
WHERE id = sqlc.arg(id) AND NOT (status = 'canceled' AND COALESCE(error, '') = 'operator_canceled');

-- name: DeleteAutomationRun :execrows
DELETE FROM automation_runs WHERE id = sqlc.arg(id);

-- name: GetAutomationRun :one
SELECT id, profile_id, job_id, trigger_id, session_id, task_id, task_run_id, fire_id,
       status, attempt, scheduled_at, started_at, ended_at, error,
	   delivery_error, delivery_error_at, loop_run_id, metadata_json
FROM automation_runs WHERE id = sqlc.arg(id);

-- name: UpsertAutomationJobOverlay :exec
INSERT INTO automation_job_overlays (job_id, enabled_override, updated_at)
VALUES (sqlc.arg(job_id), sqlc.arg(enabled_override), sqlc.arg(updated_at))
ON CONFLICT(job_id) DO UPDATE SET
  enabled_override = excluded.enabled_override, updated_at = excluded.updated_at;

-- name: GetAutomationJobOverlay :one
SELECT job_id, enabled_override, updated_at
FROM automation_job_overlays WHERE job_id = sqlc.arg(job_id);

-- name: ListAutomationJobOverlays :many
SELECT job_id, enabled_override, updated_at
FROM automation_job_overlays ORDER BY job_id ASC;

-- name: DeleteAutomationJobOverlay :exec
DELETE FROM automation_job_overlays WHERE job_id = sqlc.arg(job_id);

-- name: UpsertAutomationTriggerOverlay :exec
INSERT INTO automation_trigger_overlays (trigger_id, enabled_override, updated_at)
VALUES (sqlc.arg(trigger_id), sqlc.arg(enabled_override), sqlc.arg(updated_at))
ON CONFLICT(trigger_id) DO UPDATE SET
  enabled_override = excluded.enabled_override, updated_at = excluded.updated_at;

-- name: GetAutomationTriggerOverlay :one
SELECT trigger_id, enabled_override, updated_at
FROM automation_trigger_overlays WHERE trigger_id = sqlc.arg(trigger_id);

-- name: ListAutomationTriggerOverlays :many
SELECT trigger_id, enabled_override, updated_at
FROM automation_trigger_overlays ORDER BY trigger_id ASC;

-- name: DeleteAutomationTriggerOverlay :exec
DELETE FROM automation_trigger_overlays WHERE trigger_id = sqlc.arg(trigger_id);

-- name: InsertAutomationJob :exec
INSERT INTO automation_jobs (
 action_id, action_linked_by, precheck_json, target_instance_scope, expires_at, delivery_mode, respect_quiet_window, required_reads,
 authored_by, author_level, author_words_json, author_instance_id, failure_limit, grant_ceiling,
  profile_id,
  id, scope, name, agent_name, workspace_id, prompt, schedule, task,
  enabled, retry, fire_limit, source, target_kind, loop_workspace_id,
	loop_name, loop_inputs, loop_input_mapping, loop_input_command, created_at, updated_at
) VALUES (
 sqlc.arg(action_id), sqlc.arg(action_linked_by), sqlc.arg(precheck_json), sqlc.arg(target_instance_scope), sqlc.narg(expires_at), sqlc.arg(delivery_mode), sqlc.arg(respect_quiet_window), sqlc.arg(required_reads),
 sqlc.arg(authored_by), sqlc.arg(author_level), sqlc.arg(author_words_json), sqlc.arg(author_instance_id), sqlc.arg(failure_limit), sqlc.arg(grant_ceiling),
  sqlc.arg(profile_id),
  sqlc.arg(id), sqlc.arg(scope), sqlc.arg(name), sqlc.arg(agent_name),
  sqlc.narg(workspace_id), sqlc.arg(prompt), sqlc.narg(schedule), sqlc.narg(task),
  sqlc.arg(enabled), sqlc.arg(retry), sqlc.arg(fire_limit), sqlc.arg(source),
  sqlc.arg(target_kind), sqlc.narg(loop_workspace_id), sqlc.narg(loop_name),
	sqlc.arg(loop_inputs), sqlc.arg(loop_input_mapping), sqlc.arg(loop_input_command), sqlc.arg(created_at), sqlc.arg(updated_at)
);

-- name: UpdateAutomationJob :execrows
UPDATE automation_jobs SET
 action_id=sqlc.arg(action_id), action_linked_by=sqlc.arg(action_linked_by),
 precheck_json=sqlc.arg(precheck_json), target_instance_scope=sqlc.arg(target_instance_scope), expires_at=sqlc.narg(expires_at), delivery_mode=sqlc.arg(delivery_mode), respect_quiet_window=sqlc.arg(respect_quiet_window), required_reads=sqlc.arg(required_reads),
 authored_by = sqlc.arg(authored_by), author_level = sqlc.arg(author_level), author_words_json = sqlc.arg(author_words_json), author_instance_id = sqlc.arg(author_instance_id),
 failure_limit = sqlc.arg(failure_limit),
 grant_ceiling = CASE WHEN CAST(sqlc.arg(operator) AS BOOLEAN) THEN sqlc.arg(grant_ceiling) WHEN grant_ceiling = 'unrestricted' AND sqlc.arg(grant_ceiling) = 'unrestricted' THEN 'unrestricted' ELSE '' END,
  scope = sqlc.arg(scope), name = sqlc.arg(name), agent_name = sqlc.arg(agent_name),
  workspace_id = sqlc.narg(workspace_id), prompt = sqlc.arg(prompt),
  schedule = sqlc.narg(schedule), task = sqlc.narg(task), enabled = sqlc.arg(enabled),
  retry = sqlc.arg(retry), fire_limit = sqlc.arg(fire_limit), source = sqlc.arg(source),
  target_kind = sqlc.arg(target_kind), loop_workspace_id = sqlc.narg(loop_workspace_id),
  loop_name = sqlc.narg(loop_name), loop_inputs = sqlc.arg(loop_inputs),
	loop_input_mapping = sqlc.arg(loop_input_mapping), loop_input_command = sqlc.arg(loop_input_command),
  updated_at = sqlc.arg(updated_at)
WHERE id = sqlc.arg(id);

-- name: DeleteAutomationJob :execrows
DELETE FROM automation_jobs WHERE id = sqlc.arg(id);

-- name: GetAutomationJob :one
SELECT * FROM automation_jobs WHERE id = sqlc.arg(id);

-- name: InsertAutomationTrigger :exec
INSERT INTO automation_triggers (
 grant_ceiling,
  profile_id,
  id, scope, name, agent_name, workspace_id, prompt, event, filter, filter_rules_json, template_id, template_config_json,
  enabled, retry, fire_limit, source, webhook_id, endpoint_slug, webhook_secret_ref,
  target_kind, target_instance_scope, loop_workspace_id, loop_name, loop_inputs, loop_input_mapping,
  loop_input_command,
	created_at, updated_at
) VALUES (
 sqlc.arg(grant_ceiling),
  sqlc.arg(profile_id),
  sqlc.arg(id), sqlc.arg(scope), sqlc.arg(name), sqlc.arg(agent_name),
  sqlc.narg(workspace_id), sqlc.arg(prompt), sqlc.arg(event), sqlc.arg(filter),
  sqlc.arg(filter_rules_json), sqlc.arg(template_id), sqlc.arg(template_config_json),
  sqlc.arg(enabled), sqlc.arg(retry), sqlc.arg(fire_limit), sqlc.arg(source),
  sqlc.narg(webhook_id), sqlc.narg(endpoint_slug), sqlc.narg(webhook_secret_ref),
  sqlc.arg(target_kind), sqlc.arg(target_instance_scope), sqlc.narg(loop_workspace_id), sqlc.narg(loop_name),
	sqlc.arg(loop_inputs), sqlc.arg(loop_input_mapping), sqlc.arg(loop_input_command), sqlc.arg(created_at), sqlc.arg(updated_at)
);

-- name: UpdateAutomationTrigger :execrows
UPDATE automation_triggers SET
 grant_ceiling = CASE WHEN CAST(sqlc.arg(operator) AS BOOLEAN) THEN sqlc.arg(grant_ceiling) WHEN grant_ceiling = 'unrestricted' AND sqlc.arg(grant_ceiling) = 'unrestricted' THEN 'unrestricted' ELSE '' END,
  scope = sqlc.arg(scope), name = sqlc.arg(name), agent_name = sqlc.arg(agent_name),
  workspace_id = sqlc.narg(workspace_id), prompt = sqlc.arg(prompt), event = sqlc.arg(event),
  filter_rules_json = sqlc.arg(filter_rules_json), template_id = sqlc.arg(template_id),
  template_config_json = sqlc.arg(template_config_json), filter = sqlc.arg(filter), enabled = sqlc.arg(enabled), retry = sqlc.arg(retry),
  fire_limit = sqlc.arg(fire_limit), source = sqlc.arg(source),
  webhook_id = sqlc.narg(webhook_id), endpoint_slug = sqlc.narg(endpoint_slug),
  webhook_secret_ref = sqlc.narg(webhook_secret_ref), target_kind = sqlc.arg(target_kind), target_instance_scope = sqlc.arg(target_instance_scope),
  loop_workspace_id = sqlc.narg(loop_workspace_id), loop_name = sqlc.narg(loop_name),
	loop_inputs = sqlc.arg(loop_inputs), loop_input_mapping = sqlc.arg(loop_input_mapping),
  loop_input_command = sqlc.arg(loop_input_command), updated_at = sqlc.arg(updated_at)
WHERE id = sqlc.arg(id);

-- name: DeleteAutomationTrigger :execrows
DELETE FROM automation_triggers WHERE id = sqlc.arg(id);

-- name: GetAutomationTrigger :one
SELECT grant_ceiling, id, profile_id, scope, name, agent_name, workspace_id, prompt, event, filter, filter_rules_json, template_id, template_config_json,
       enabled, retry, fire_limit, source, webhook_id, endpoint_slug,
       webhook_secret_ref, target_kind, target_instance_scope, loop_workspace_id, loop_name,
	   loop_inputs, loop_input_mapping, loop_input_command, created_at, updated_at
FROM automation_triggers WHERE id = sqlc.arg(id);

-- name: SettleAutomationRun :execrows
UPDATE automation_runs SET status = sqlc.arg(status), error = sqlc.arg(error), ended_at = sqlc.arg(ended_at)
WHERE id = sqlc.arg(id) AND status = sqlc.arg(expected_status)
 AND status IN ('scheduled', 'running')
 AND COALESCE(session_id, '') = sqlc.arg(expected_session_id)
 AND COALESCE(task_id, '') = sqlc.arg(expected_task_id)
 AND COALESCE(task_run_id, '') = sqlc.arg(expected_task_run_id)
 AND COALESCE(loop_run_id, '') = sqlc.arg(expected_loop_run_id);

-- name: ExpireDynamicJob :execrows
UPDATE automation_jobs SET enabled = FALSE, updated_at = sqlc.arg(updated_at)
WHERE id=sqlc.arg(id) AND source='dynamic' AND enabled=TRUE AND expires_at=sqlc.narg(expires_at);

-- name: DisableExpiredJobCatalog :exec
UPDATE automation_job_catalog_entries SET enabled=FALSE WHERE job_id=?;

-- name: DeleteRemovedInstanceJobProjections :exec
DELETE FROM automation_jobs WHERE target_kind='agent_instance'
 AND id IN (SELECT value FROM json_each(sqlc.arg(ids)))
 AND NOT EXISTS (SELECT 1 FROM resource_records r WHERE r.kind='automation.job' AND r.id=automation_jobs.id);
