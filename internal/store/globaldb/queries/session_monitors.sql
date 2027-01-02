-- name: ListSessionMonitors :many
SELECT * FROM session_monitors WHERE NOT EXISTS (
 SELECT 1 FROM agent_instances i WHERE i.main_session_id=session_monitors.session_id
 AND i.pause_reason IN ('moving','arriving')
) ORDER BY created_at, id;

-- name: UpsertSessionMonitor :execrows
INSERT INTO session_monitors (
  id, session_id, workspace_id, profile_id, kind, description, terminal_id, until, pattern, timeout_ms,
  status, created_at, deadline_at, fired_at, reason, exit_code, owner_binding, owner_check_failed_at, version,
  branch, repo_key, pr_cursor, fire_count, last_fired_at, target_session_ids, states, targets, target_scopes,
  browser_tab_id, status_min, computer_id
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
  status = excluded.status,
  fired_at = excluded.fired_at,
  reason = excluded.reason,
  exit_code = excluded.exit_code,
  owner_binding = excluded.owner_binding,
  owner_check_failed_at = excluded.owner_check_failed_at,
  targets = excluded.targets,
  target_scopes = excluded.target_scopes,
  version = excluded.version,
  pr_cursor = excluded.pr_cursor,
  fire_count = excluded.fire_count,
  last_fired_at = excluded.last_fired_at
WHERE excluded.version > session_monitors.version;

-- name: PruneFinishedSessionMonitors :exec
DELETE FROM session_monitors
WHERE status NOT IN ('active', 'delivering') AND fired_at != '' AND fired_at < ?;
