-- name: InsertBrowserLoginRequest :exec
INSERT INTO browser_login_requests (
  id, tab_id, profile_id, requester_actor_kind, requester_actor_id, session_id, reason,
  expected_url_pattern, status, delivery_mode, created_at, deadline_at
) VALUES (
  sqlc.arg(id), sqlc.arg(tab_id), sqlc.arg(profile_id), sqlc.arg(requester_actor_kind),
  sqlc.arg(requester_actor_id), sqlc.narg(session_id), sqlc.arg(reason), sqlc.arg(expected_url_pattern),
  'pending', sqlc.arg(delivery_mode), sqlc.arg(created_at), sqlc.arg(deadline_at)
);

-- name: GetBrowserLoginRequest :one
SELECT * FROM browser_login_requests
WHERE profile_id = sqlc.arg(profile_id) AND id = sqlc.arg(id);

-- name: ListUnacknowledgedBrowserLoginRequests :many
SELECT * FROM browser_login_requests
WHERE profile_id = sqlc.arg(profile_id) AND delivery_state != 'acknowledged'
ORDER BY created_at, id;

-- name: ResolveBrowserLoginRequest :execrows
UPDATE browser_login_requests
SET status = sqlc.arg(status), resolved_at = sqlc.arg(resolved_at),
    resolved_by_actor_id = sqlc.narg(resolved_by_actor_id)
WHERE profile_id = sqlc.arg(profile_id) AND id = sqlc.arg(id) AND status = 'pending'
  AND sqlc.arg(status) != 'pending';

-- name: MarkBrowserLoginDelivered :execrows
UPDATE browser_login_requests SET delivery_state = 'delivered'
WHERE profile_id = sqlc.arg(profile_id) AND id = sqlc.arg(id)
  AND status != 'pending' AND delivery_state = 'pending';

-- name: AcknowledgeBrowserLoginRequest :execrows
UPDATE browser_login_requests SET delivery_state = 'acknowledged'
WHERE profile_id = sqlc.arg(profile_id) AND id = sqlc.arg(id)
  AND status != 'pending' AND delivery_state != 'acknowledged';

-- name: DeleteBrowserLoginRequest :execrows
DELETE FROM browser_login_requests
WHERE profile_id = sqlc.arg(profile_id) AND id = sqlc.arg(id) AND delivery_state = 'acknowledged';

-- name: CloseBrowserLoginsForTab :execrows
UPDATE browser_login_requests
SET status = 'tab_closed', close_reason = sqlc.arg(close_reason), resolved_at = sqlc.narg(resolved_at)
WHERE profile_id = sqlc.arg(profile_id) AND tab_id = sqlc.arg(tab_id) AND status = 'pending';

-- name: ListPendingBrowserLogins :many
SELECT * FROM browser_login_requests
WHERE profile_id = sqlc.arg(profile_id) AND status = 'pending' ORDER BY created_at, id;
