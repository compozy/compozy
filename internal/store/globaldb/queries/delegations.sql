-- name: GetAttachedDelegation :one
SELECT * FROM session_subagent_remotes WHERE subagent_id = ? AND attached = 1;

-- name: GetSourceDelegation :one
SELECT * FROM session_subagent_remotes WHERE delegation_id = ?;

-- name: GetTargetDelegation :one
SELECT * FROM remote_delegations WHERE source_computer_id = ? AND delegation_id = ?;

-- name: ListSourceDelegations :many
SELECT * FROM session_subagent_remotes WHERE phase <> 'closed' ORDER BY computer_id, delegation_id;

-- name: ListTargetDelegations :many
SELECT * FROM remote_delegations WHERE phase <> 'closed' ORDER BY source_computer_id, delegation_id;

-- name: UpdateDelegationReturns :execrows
UPDATE session_subagents SET remote_json = sqlc.arg(remote_json), file_return_json = sqlc.arg(file_return_json),
 updated_at = sqlc.arg(updated_at)
WHERE id = sqlc.arg(id) AND settled_at IS NOT NULL;

-- name: WriteDelegationRoster :execrows
UPDATE session_subagents SET remote_json = sqlc.arg(remote_json), placement_json = sqlc.arg(placement_json),
 child_activity = sqlc.arg(child_activity),
 pending_task = CASE WHEN sqlc.narg(settled_at) IS NULL THEN pending_task ELSE NULL END,
 status = sqlc.arg(status), work_state = sqlc.arg(work_state), progress = sqlc.arg(progress),
 result = sqlc.narg(result), error = sqlc.narg(error), result_truncated = sqlc.arg(result_truncated),
 file_return_json = sqlc.arg(file_return_json), delivery = sqlc.arg(delivery),
 started_at = sqlc.narg(started_at), settled_at = sqlc.narg(settled_at), updated_at = sqlc.arg(updated_at)
WHERE id = sqlc.arg(id) AND status IN ('queued','running','waiting');

-- name: PruneSourceDelegations :exec
DELETE FROM session_subagent_remotes WHERE phase = 'closed' AND updated_at < ?
 AND (request_json = '' OR CASE WHEN json_valid(bundle_json) THEN json_extract(bundle_json,'$.Released') = 1 ELSE 0 END);

-- name: DeleteExpiredTargetDelegation :execrows
DELETE FROM remote_delegations
WHERE source_computer_id = ? AND delegation_id = ? AND updated_at = ?
 AND (phase = 'closed' OR (phase = 'settled' AND source_unlinked_at <> ''));

-- name: InsertSourceDelegation :execrows
INSERT INTO session_subagent_remotes (delegation_id, subagent_id, attached, computer_id, attempt, phase, grant_json, request_json, bundle_json, attempts_json, start_sent_at, revision, cancel_requested_at, cancel_reason, last_contact_at, return_json, created_at, updated_at)
VALUES (sqlc.arg(delegation_id), sqlc.arg(subagent_id), sqlc.arg(attached), sqlc.arg(computer_id), sqlc.arg(attempt), sqlc.arg(phase), sqlc.arg(grant_json), sqlc.arg(request_json), sqlc.arg(bundle_json), sqlc.arg(attempts_json), sqlc.arg(start_sent_at), sqlc.arg(revision), sqlc.arg(cancel_requested_at), sqlc.arg(cancel_reason), sqlc.arg(last_contact_at), sqlc.arg(return_json), sqlc.arg(created_at), sqlc.arg(updated_at)) ON CONFLICT DO NOTHING;

-- name: UpdateSourceDelegation :execrows
UPDATE session_subagent_remotes SET
 attached = sqlc.arg(attached),
 computer_id = sqlc.arg(computer_id),
 attempt = sqlc.arg(attempt),
 phase = sqlc.arg(phase),
 grant_json = sqlc.arg(grant_json),
 request_json = sqlc.arg(request_json),
 bundle_json = sqlc.arg(bundle_json),
 attempts_json = sqlc.arg(attempts_json),
 start_sent_at = sqlc.arg(start_sent_at),
 revision = sqlc.arg(revision),
 cancel_requested_at = sqlc.arg(cancel_requested_at),
 cancel_reason = sqlc.arg(cancel_reason),
 last_contact_at = sqlc.arg(last_contact_at),
 return_json = sqlc.arg(return_json),
 updated_at = sqlc.arg(updated_at)
WHERE delegation_id = sqlc.arg(delegation_id) AND phase = sqlc.arg(old_phase)
 AND revision = sqlc.arg(old_revision) AND updated_at = sqlc.arg(old_updated_at)
 AND cancel_requested_at = sqlc.arg(old_cancel)
 AND (request_json = '' OR request_json = sqlc.arg(request_json))
 AND (attached = 1 OR start_sent_at = sqlc.arg(start_sent_at))
 AND attempt = sqlc.arg(old_attempt) AND attached = sqlc.arg(old_attached)
 AND (start_sent_at = '' OR (computer_id = sqlc.arg(computer_id) AND start_sent_at = sqlc.arg(start_sent_at)));

-- name: InsertTargetDelegation :execrows
INSERT INTO remote_delegations (source_computer_id, delegation_id, request_digest, phase, request_json, progress_json, session_id, workspace_id, worktree_id, manifest_json, parts_json, prepared_json, reserved_until, cancel_requested_at, revision, state_json, result_json, last_seen_at, source_unlinked_at, created_at, updated_at)
VALUES (sqlc.arg(source_computer_id), sqlc.arg(delegation_id), sqlc.arg(request_digest), sqlc.arg(phase), sqlc.arg(request_json), sqlc.arg(progress_json), sqlc.arg(session_id), sqlc.arg(workspace_id), sqlc.arg(worktree_id), sqlc.arg(manifest_json), sqlc.arg(parts_json), sqlc.arg(prepared_json), sqlc.arg(reserved_until), sqlc.arg(cancel_requested_at), sqlc.arg(revision), sqlc.arg(state_json), sqlc.arg(result_json), sqlc.arg(last_seen_at), sqlc.arg(source_unlinked_at), sqlc.arg(created_at), sqlc.arg(updated_at)) ON CONFLICT DO NOTHING;

-- name: UpdateTargetDelegation :execrows
UPDATE remote_delegations SET
 phase = sqlc.arg(phase),
 request_json = sqlc.arg(request_json),
 progress_json = sqlc.arg(progress_json),
 session_id = sqlc.arg(session_id),
 workspace_id = sqlc.arg(workspace_id),
 worktree_id = sqlc.arg(worktree_id),
 parts_json = sqlc.arg(parts_json),
 prepared_json = sqlc.arg(prepared_json),
 reserved_until = sqlc.arg(reserved_until),
 cancel_requested_at = sqlc.arg(cancel_requested_at),
 revision = sqlc.arg(revision),
 state_json = sqlc.arg(state_json),
 result_json = sqlc.arg(result_json),
 last_seen_at = max(last_seen_at, CAST(sqlc.arg(last_seen_at) AS TEXT)),
 source_unlinked_at = sqlc.arg(source_unlinked_at),
 updated_at = sqlc.arg(updated_at)
WHERE delegation_id = sqlc.arg(delegation_id)
 AND (request_json = '' OR request_json = sqlc.arg(request_json))
 AND (prepared_json = '' OR prepared_json = sqlc.arg(prepared_json))
 AND (result_json = '' OR result_json = sqlc.arg(result_json)) AND phase = sqlc.arg(old_phase)
 AND revision = sqlc.arg(old_revision) AND updated_at = sqlc.arg(old_updated_at)
 AND cancel_requested_at = sqlc.arg(old_cancel)
 AND (CAST(sqlc.arg(silent_since) AS TEXT) = '' OR last_seen_at = sqlc.arg(silent_since))
 AND source_computer_id = sqlc.arg(source_computer_id);

-- name: TouchTargetDelegation :exec
UPDATE remote_delegations SET last_seen_at = max(last_seen_at, CAST(sqlc.arg(contact) AS TEXT))
WHERE source_computer_id = sqlc.arg(source_computer_id) AND delegation_id = sqlc.arg(delegation_id) AND phase <> 'closed';

-- name: DelegationInputsToRelease :many
SELECT * FROM session_subagent_remotes WHERE (phase IN ('closed','running','returning') OR attached = 0)
 AND CASE WHEN json_valid(bundle_json) THEN coalesce(json_extract(bundle_json,'$.Released'),0) = 0 ELSE 1 END;

-- name: ExpiredTargetDelegations :many
SELECT * FROM remote_delegations WHERE (phase = 'closed' AND updated_at < sqlc.arg(cutoff))
 OR (phase = 'settled' AND source_unlinked_at <> '' AND source_unlinked_at < sqlc.arg(cutoff));

-- name: HasLiveTargetDelegation :one
SELECT EXISTS (SELECT 1 FROM remote_delegations
 WHERE session_id = ? AND phase NOT IN ('settled', 'closed'));
