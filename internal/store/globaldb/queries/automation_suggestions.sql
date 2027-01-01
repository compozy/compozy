-- name: GetAutomationSuggestion :one
SELECT id, profile_id, workspace_id, source, dedup_key, status, payload, created_at, resolved_at, evidence_json, person_only
FROM automation_suggestions
WHERE profile_id = sqlc.arg(profile_id)
  AND workspace_id IS sqlc.narg(workspace_id) AND id = sqlc.arg(id);

-- name: GetAutomationSuggestionByDedupKey :one
SELECT id, profile_id, workspace_id, source, dedup_key, status, payload, created_at, resolved_at, evidence_json, person_only
FROM automation_suggestions
WHERE profile_id = sqlc.arg(profile_id)
  AND workspace_id IS sqlc.narg(workspace_id) AND dedup_key = sqlc.arg(dedup_key);

-- name: CountPendingAutomationSuggestions :one
SELECT COUNT(*) FROM automation_suggestions
WHERE profile_id = sqlc.arg(profile_id)
  AND workspace_id IS sqlc.narg(workspace_id) AND status = 'pending';

-- name: InsertAutomationSuggestion :exec
INSERT INTO automation_suggestions (
  profile_id,
  id, workspace_id, source, dedup_key, status, payload, created_at, resolved_at, evidence_json, person_only
) VALUES (
  sqlc.arg(profile_id),
  sqlc.arg(id), sqlc.arg(workspace_id), sqlc.arg(source), sqlc.arg(dedup_key),
  sqlc.arg(status), sqlc.arg(payload), sqlc.arg(created_at), sqlc.narg(resolved_at), sqlc.arg(evidence_json),
  sqlc.arg(person_only)
);

-- name: ListAutomationSuggestions :many
SELECT id, profile_id, workspace_id, source, dedup_key, status, payload, created_at, resolved_at, evidence_json, person_only
FROM automation_suggestions
WHERE profile_id = sqlc.arg(profile_id)
  AND workspace_id IS sqlc.narg(workspace_id)
  AND (CAST(sqlc.arg(status) AS TEXT) = '' OR status = CAST(sqlc.arg(status) AS TEXT))
ORDER BY created_at ASC, id ASC;

-- name: ListAutomationSuggestionsAllProfiles :many
SELECT id, profile_id, workspace_id, source, dedup_key, status, payload, created_at, resolved_at, evidence_json, person_only
FROM automation_suggestions
WHERE workspace_id IS sqlc.narg(workspace_id)
  AND (CAST(sqlc.arg(status) AS TEXT) = '' OR status = CAST(sqlc.arg(status) AS TEXT))
ORDER BY created_at ASC, id ASC;

-- name: ListAcceptedAutomationSuggestionsAllProfiles :many
SELECT id, profile_id, workspace_id, source, dedup_key, status, payload, created_at, resolved_at, evidence_json, person_only
FROM automation_suggestions
WHERE status = 'accepted'
ORDER BY created_at ASC, id ASC;

-- name: ResolveAutomationSuggestion :execrows
UPDATE automation_suggestions
SET status = sqlc.arg(status), resolved_at = sqlc.arg(resolved_at)
WHERE profile_id = sqlc.arg(profile_id)
  AND workspace_id IS sqlc.narg(workspace_id) AND id = sqlc.arg(id) AND status = 'pending';

-- name: RollbackAutomationSuggestionAcceptance :execrows
UPDATE automation_suggestions
SET status = 'pending', resolved_at = NULL
WHERE profile_id = sqlc.arg(profile_id)
  AND workspace_id IS sqlc.narg(workspace_id) AND id = sqlc.arg(id)
  AND status = 'accepted' AND resolved_at = sqlc.arg(resolved_at);

-- name: ListAutomationSuggestionsAggregate :many
SELECT id, profile_id, workspace_id, source, dedup_key, status, payload, created_at, resolved_at, evidence_json, person_only
FROM automation_suggestions
WHERE (sqlc.arg(all_profiles) OR profile_id = sqlc.arg(profile_id))
AND (CAST(sqlc.arg(status) AS TEXT) = '' OR status = CAST(sqlc.arg(status) AS TEXT))
ORDER BY created_at ASC, id ASC;

-- name: ReopenAutomationSuggestion :execrows
UPDATE automation_suggestions
SET status = 'pending', created_at = sqlc.arg(created_at), resolved_at = NULL,
    payload = sqlc.arg(payload), evidence_json = sqlc.arg(evidence_json)
WHERE profile_id = sqlc.arg(profile_id) AND workspace_id IS sqlc.narg(workspace_id)
  AND id = sqlc.arg(id) AND source = 'usage' AND status = 'dismissed';

-- name: AcceptAutomationSuggestionJob :execrows
UPDATE automation_suggestions
SET status = 'accepted', resolved_at = sqlc.arg(resolved_at), payload = sqlc.arg(payload)
WHERE profile_id = sqlc.arg(profile_id) AND workspace_id IS sqlc.narg(workspace_id)
  AND id = sqlc.arg(id) AND created_at = sqlc.arg(created_at) AND status = 'pending';

-- name: ListSuggestionSchedulePrompts :many
SELECT prompt FROM automation_jobs
WHERE profile_id = sqlc.arg(profile_id) AND workspace_id IS sqlc.narg(workspace_id)
  AND schedule IS NOT NULL
UNION ALL
SELECT CAST(json_extract(spec_json, '$.prompt') AS TEXT) FROM resource_records
WHERE kind = 'automation.job' AND json_extract(spec_json, '$.profile_id') = sqlc.arg(profile_id)
  AND json_extract(spec_json, '$.workspace_id') IS sqlc.narg(workspace_id)
  AND json_extract(spec_json, '$.schedule') IS NOT NULL;

-- name: MarkSuggestionRecovered :exec
UPDATE automation_suggestions SET payload = sqlc.arg(payload)
WHERE profile_id = sqlc.arg(profile_id) AND workspace_id IS sqlc.narg(workspace_id)
  AND id = sqlc.arg(id) AND created_at = sqlc.arg(created_at) AND status = 'accepted';

-- name: DeleteHiddenAutomationStarter :execrows
DELETE FROM automation_suggestions
WHERE automation_suggestions.profile_id = sqlc.arg(profile_id) AND automation_suggestions.workspace_id IS sqlc.narg(workspace_id)
  AND automation_suggestions.id = sqlc.arg(id) AND dedup_key = sqlc.arg(dedup_key)
  AND source = 'catalog' AND status = 'pending' AND resolved_at IS NULL
  AND json_array_length(evidence_json) = 0
  AND EXISTS (
    SELECT 1 FROM automation_jobs
      WHERE automation_jobs.profile_id = sqlc.arg(profile_id) AND automation_jobs.workspace_id IS sqlc.narg(workspace_id)
    UNION ALL
    SELECT 1 FROM automation_triggers
      WHERE automation_triggers.profile_id = sqlc.arg(profile_id) AND automation_triggers.workspace_id IS sqlc.narg(workspace_id)
    UNION ALL
    SELECT 1 FROM resource_records
      WHERE kind IN ('automation.job', 'automation.trigger')
        AND json_extract(spec_json, '$.profile_id') = sqlc.arg(profile_id)
        AND json_extract(spec_json, '$.workspace_id') IS sqlc.narg(workspace_id)
  );
