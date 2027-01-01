-- name: ListSessionProcessObservations :many
SELECT * FROM session_process_observations ORDER BY pid, started_at;

-- name: UpsertSessionProcessObservation :exec
INSERT INTO session_process_observations (
  pid, started_at, session_id, workspace_id, profile_id, session_name,
  pgid, first_seen, group_observed_at, attribution, kernel_token, terminal_id, terminal_run
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(pid, started_at) DO UPDATE SET
  session_id = excluded.session_id,
  workspace_id = excluded.workspace_id,
  profile_id = excluded.profile_id,
  session_name = excluded.session_name,
  pgid = excluded.pgid,
  group_observed_at = excluded.group_observed_at,
  attribution = excluded.attribution,
  kernel_token = excluded.kernel_token,
  terminal_id = excluded.terminal_id,
  terminal_run = excluded.terminal_run;

-- name: DeleteSessionProcessObservation :exec
DELETE FROM session_process_observations WHERE pid = ? AND started_at = ?;

-- name: MarkExtensionArchiveCaptureFailed :exec
INSERT OR IGNORE INTO extension_archive_capture_failures (session_id) VALUES (?);

-- name: ExtensionArchiveCaptureFailed :one
SELECT CAST(EXISTS(SELECT 1 FROM extension_archive_capture_failures WHERE session_id = sqlc.arg(session_id)) AS BOOLEAN);
