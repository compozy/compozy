-- name: CountScopedHeldActions :many
SELECT p.approval_status, coalesce(p.execution_status, '') AS execution_state, count(*) AS count,
       CAST(min(p.requested_at) AS INTEGER) AS first_at
FROM tool_approval_pending p
JOIN agent_instances i ON i.id = p.instance_id AND i.profile_id = p.profile_id
WHERE i.profile_id = sqlc.arg(profile_id) AND i.workspace_id = sqlc.arg(workspace_id)
  AND p.origin IN ('hosted_tool', 'provider_request')
GROUP BY p.approval_status, p.execution_status;
