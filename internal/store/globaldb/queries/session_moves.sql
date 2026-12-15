-- name: GetSessionMove :one
SELECT * FROM session_moves WHERE move_id = ?;

-- name: GetLatestSessionMove :one
SELECT * FROM session_moves
WHERE session_id = ? AND session_id <> ''
  AND (role = 'source' OR phase IN ('preparing', 'prepared', 'active'))
ORDER BY created_at DESC, move_id DESC LIMIT 1;

-- name: GetSessionMoveAncestor :one
-- Follow the same workspace/profile hierarchy as ListSessionDescendants.
-- A continued or forked session starts its own hierarchy.
WITH RECURSIVE ancestors(id) AS (
  SELECT s.id FROM sessions AS s
  WHERE s.id = sqlc.arg(session_id) AND s.parent_session_id IS NOT NULL
    AND s.lineage_kind NOT IN ('continue', 'fork')
  UNION
  SELECT parent.id FROM ancestors AS a
  JOIN sessions AS child ON child.id = a.id
  JOIN sessions AS parent ON parent.id = child.parent_session_id
  WHERE child.workspace_id = parent.workspace_id AND child.profile_id = parent.profile_id
    AND child.lineage_kind NOT IN ('continue', 'fork')
)
SELECT root.id FROM ancestors AS a JOIN sessions AS root ON root.id = a.id
WHERE root.id <> sqlc.arg(session_id)
  AND (COALESCE(root.parent_session_id, '') = '' OR root.lineage_kind IN ('continue', 'fork'))
LIMIT 1;

-- name: ListOpenSessionMoves :many
SELECT * FROM session_moves
WHERE phase NOT IN ('moved', 'active', 'aborted')
ORDER BY created_at, move_id;

-- name: GetSessionMoveRoute :one
SELECT * FROM session_move_routes WHERE move_id = ?;

-- name: GetOpenSessionMoveRequest :one
SELECT * FROM session_move_requests
WHERE session_id = ? AND status IN ('pending', 'confirmed');

-- name: InsertSessionMove :execrows
INSERT INTO session_moves (
    move_id, role, session_id, workspace_id, profile_id,
    protocol, phase, pending_reason, phase_entered_at, deadline_at,
    setup_allowance_ms, setup_started_at, attempt, prepare_step, writers_revision,
    admitted_json, grant_json, runtime_resume, controller_computer_id, controller_seen_at,
    generation, chain_root_computer_id, chain_root_session_id, source_computer_id, source_computer_name,
    source_session_id, target_computer_id, target_computer_name, target_session_id, request_fingerprint,
    payload_digest, source_signing_kid, source_signing_jwk, decision_token, snapshot_json,
    writers_json, monitors_json, owned_resources_json, prepared_receipt_json, activation_receipt_json,
    worktree_disposition, worktree_reason, bundle_path, retained_until, error_code,
    error_message, created_at, updated_at
) VALUES (
    sqlc.arg(move_id), sqlc.arg(role), sqlc.arg(session_id), sqlc.arg(workspace_id),
    sqlc.arg(profile_id), sqlc.arg(protocol), sqlc.arg(phase), sqlc.arg(pending_reason),
    sqlc.arg(phase_entered_at), sqlc.narg(deadline_at), sqlc.arg(setup_allowance_ms), sqlc.narg(setup_started_at),
    sqlc.arg(attempt), sqlc.arg(prepare_step), sqlc.arg(writers_revision), sqlc.arg(admitted_json),
    sqlc.arg(grant_json), sqlc.arg(runtime_resume), sqlc.arg(controller_computer_id), sqlc.narg(controller_seen_at),
    sqlc.arg(generation), sqlc.arg(chain_root_computer_id), sqlc.arg(chain_root_session_id), sqlc.arg(source_computer_id),
    sqlc.arg(source_computer_name), sqlc.arg(source_session_id), sqlc.arg(target_computer_id), sqlc.arg(target_computer_name),
    sqlc.arg(target_session_id), sqlc.arg(request_fingerprint), sqlc.arg(payload_digest), sqlc.arg(source_signing_kid),
    sqlc.arg(source_signing_jwk), sqlc.arg(decision_token), sqlc.arg(snapshot_json), sqlc.arg(writers_json),
    sqlc.arg(monitors_json), sqlc.arg(owned_resources_json), sqlc.arg(prepared_receipt_json), sqlc.arg(activation_receipt_json),
    sqlc.arg(worktree_disposition), sqlc.arg(worktree_reason), sqlc.arg(bundle_path), sqlc.narg(retained_until),
    sqlc.arg(error_code), sqlc.arg(error_message), sqlc.arg(created_at), sqlc.arg(updated_at)
)
ON CONFLICT(move_id) DO UPDATE SET
    session_id = excluded.session_id,
    workspace_id = excluded.workspace_id,
    profile_id = excluded.profile_id,
    protocol = excluded.protocol,
    phase = excluded.phase,
    pending_reason = excluded.pending_reason,
    phase_entered_at = excluded.phase_entered_at,
    deadline_at = excluded.deadline_at,
    setup_allowance_ms = excluded.setup_allowance_ms,
    setup_started_at = excluded.setup_started_at,
    attempt = excluded.attempt,
    prepare_step = excluded.prepare_step,
    writers_revision = excluded.writers_revision,
    admitted_json = excluded.admitted_json,
    grant_json = excluded.grant_json,
    runtime_resume = excluded.runtime_resume,
    controller_computer_id = excluded.controller_computer_id,
    controller_seen_at = excluded.controller_seen_at,
    generation = excluded.generation,
    chain_root_computer_id = excluded.chain_root_computer_id,
    chain_root_session_id = excluded.chain_root_session_id,
    source_computer_id = excluded.source_computer_id,
    source_computer_name = excluded.source_computer_name,
    source_session_id = excluded.source_session_id,
    target_computer_id = excluded.target_computer_id,
    target_computer_name = excluded.target_computer_name,
    target_session_id = excluded.target_session_id,
    request_fingerprint = excluded.request_fingerprint,
    payload_digest = excluded.payload_digest,
    source_signing_kid = excluded.source_signing_kid,
    source_signing_jwk = excluded.source_signing_jwk,
    decision_token = excluded.decision_token,
    snapshot_json = excluded.snapshot_json,
    writers_json = excluded.writers_json,
    monitors_json = excluded.monitors_json,
    owned_resources_json = excluded.owned_resources_json,
    prepared_receipt_json = excluded.prepared_receipt_json,
    activation_receipt_json = excluded.activation_receipt_json,
    worktree_disposition = excluded.worktree_disposition,
    worktree_reason = excluded.worktree_reason,
    bundle_path = excluded.bundle_path,
    retained_until = excluded.retained_until,
    error_code = excluded.error_code,
    error_message = excluded.error_message,
    updated_at = excluded.updated_at;

-- name: InsertSessionMoveRoute :exec
INSERT INTO session_move_routes (
    move_id, protocol, source_computer_id, target_computer_id, source_session_id,
    request_fingerprint, idempotency_key, adopted, phase, attempt,
    next_attempt_at, attempts, last_error, checkpoint_json, created_at, updated_at
) VALUES (
    sqlc.arg(move_id), sqlc.arg(protocol), sqlc.arg(source_computer_id), sqlc.arg(target_computer_id),
    sqlc.arg(source_session_id), sqlc.arg(request_fingerprint), sqlc.narg(idempotency_key), sqlc.arg(adopted),
    sqlc.arg(phase), sqlc.arg(attempt), sqlc.narg(next_attempt_at), sqlc.arg(attempts),
    sqlc.arg(last_error), sqlc.arg(checkpoint_json), sqlc.arg(created_at), sqlc.arg(updated_at)
);

-- name: InsertSessionMoveRequest :exec
INSERT INTO session_move_requests (
    request_id, session_id, computer_id, continuation_prompt, reason,
    status, superseded_by, move_id, error_code, created_at,
    resolved_at
) VALUES (
    sqlc.arg(request_id), sqlc.arg(session_id), sqlc.arg(computer_id), sqlc.arg(continuation_prompt),
    sqlc.arg(reason), sqlc.arg(status), sqlc.arg(superseded_by), sqlc.arg(move_id),
    sqlc.arg(error_code), sqlc.arg(created_at), sqlc.narg(resolved_at)
);

-- name: ListLatestSessionMovesForSessions :many
SELECT move.* FROM session_moves AS move
WHERE move.session_id IN (SELECT value FROM json_each(sqlc.arg(session_ids)))
  AND move.move_id = (
    SELECT latest.move_id FROM session_moves AS latest
    WHERE latest.session_id = move.session_id AND latest.session_id <> ''
      AND (latest.role = 'source' OR latest.phase IN ('preparing', 'prepared', 'active'))
    ORDER BY latest.created_at DESC, latest.move_id DESC LIMIT 1
  );

-- name: ListOpenSessionMoveRequestsForSessions :many
SELECT * FROM session_move_requests
WHERE session_id IN (SELECT value FROM json_each(sqlc.arg(session_ids)))
  AND status IN ('pending', 'confirmed');

-- name: ExpirePendingSessionMoveRequests :exec
UPDATE session_move_requests SET status = 'expired', resolved_at = sqlc.arg(resolved_at)
WHERE session_id IN (SELECT value FROM json_each(sqlc.arg(session_ids))) AND status = 'pending';

-- name: GetSessionArchiveMoveBlock :one
SELECT * FROM session_moves
WHERE session_id IN (SELECT value FROM json_each(sqlc.arg(session_ids))) AND session_id <> ''
  AND ((role = 'source' AND phase IN ('pending', 'freezing', 'exporting', 'committed', 'moved'))
    OR (role = 'target' AND phase IN ('preparing', 'prepared')))
ORDER BY created_at DESC, move_id DESC LIMIT 1;

-- name: SealMovedSession :execrows
UPDATE sessions SET archived_at = sqlc.arg(archived_at), updated_at = sqlc.arg(archived_at)
WHERE id = sqlc.arg(session_id) AND state = 'stopped' AND archived_at IS NULL;

-- name: DeleteUnverifiedMoveAbort :exec
DELETE FROM session_moves WHERE move_id = ? AND phase = 'abort_unverified';

-- name: ListUnsettledMoveEffects :many
SELECT * FROM session_moves
WHERE (role = 'source' AND phase = 'aborted' AND snapshot_json <> ''
       AND CASE WHEN protocol = sqlc.arg(protocol)
           THEN COALESCE(json_extract(snapshot_json, '$.abort_settled'), 0) = 0 ELSE 1 END)
   OR (phase = 'active' AND owned_resources_json <> ''
       AND CASE WHEN protocol = sqlc.arg(protocol)
           THEN COALESCE(json_extract(owned_resources_json, '$.arrival_settled'), 0) = 0 ELSE 1 END)
ORDER BY created_at, move_id;

-- name: GetSessionMoveRouteByKey :one
SELECT * FROM session_move_routes WHERE idempotency_key = ?;

-- name: ListSessionMoveRoutes :many
SELECT * FROM session_move_routes ORDER BY created_at DESC, move_id DESC;

-- name: UpdateSessionMoveRoute :exec
UPDATE session_move_routes SET phase = sqlc.arg(phase), attempt = sqlc.arg(attempt),
    next_attempt_at = sqlc.narg(next_attempt_at), attempts = sqlc.arg(attempts),
    last_error = sqlc.arg(last_error), checkpoint_json = sqlc.arg(checkpoint_json),
    updated_at = sqlc.arg(updated_at) WHERE move_id = sqlc.arg(move_id);

-- name: ListPeerSessionMoves :many
SELECT * FROM session_moves
WHERE phase NOT IN ('moved', 'active', 'aborted')
   OR (phase = 'aborted' AND updated_at >= sqlc.arg(tombstone_since))
ORDER BY created_at, move_id;

-- name: TouchSessionMoveController :execrows
UPDATE session_moves SET controller_computer_id = sqlc.arg(controller_computer_id),
    controller_seen_at = sqlc.narg(controller_seen_at)
WHERE move_id = sqlc.arg(move_id) AND role = 'source'
  AND (controller_seen_at IS NULL OR controller_seen_at <= sqlc.narg(controller_seen_at));

-- name: ListMovedCheckoutMaintenance :many
SELECT * FROM session_moves
WHERE role = 'source' AND phase = 'moved'
  AND (worktree_disposition = 'pending'
    OR (bundle_path <> '' AND retained_until < sqlc.arg(expired_before))
    OR (worktree_disposition = 'removed' AND snapshot_json <> ''
      AND CASE WHEN protocol = sqlc.arg(protocol)
          THEN json_extract(snapshot_json, '$.Capture.MoveID') <> ''
            AND COALESCE(json_extract(snapshot_json, '$.snapshot_refs_dropped'), 0) = 0
          ELSE 1 END))
ORDER BY created_at, move_id;

-- name: ListRetainedMoveCheckouts :many
SELECT * FROM session_moves
WHERE role = 'source' AND phase = 'moved' AND worktree_disposition = 'retained'
  AND workspace_id = sqlc.arg(workspace_id)
  AND chain_root_computer_id = sqlc.arg(chain_root_computer_id)
  AND chain_root_session_id = sqlc.arg(chain_root_session_id)
ORDER BY generation DESC, move_id;

-- name: HasOtherMoveCheckoutBinding :one
SELECT CAST(EXISTS (
    SELECT 1 FROM sessions
    WHERE workspace_id = sqlc.arg(workspace_id) AND worktree_id = sqlc.arg(worktree_id)
      AND id <> sqlc.arg(owner_session_id)
) AS INTEGER) AS bound;

-- name: HasPreparedRetainedCheckout :one
SELECT CAST(EXISTS (
    SELECT 1 FROM session_moves
    WHERE role = 'target' AND phase IN ('preparing', 'prepared', 'active')
      AND workspace_id = sqlc.arg(workspace_id)
      AND owned_resources_json <> ''
      AND json_extract(owned_resources_json, '$.RetainedCheckout.MoveID') = sqlc.arg(source_move_id)
) AS INTEGER) AS reserved;

-- name: GetSessionMoveRequest :one
SELECT * FROM session_move_requests WHERE request_id = ?;

-- name: ConfirmSessionMoveRequest :execrows
UPDATE session_move_requests SET status = 'confirmed', move_id = sqlc.arg(move_id)
WHERE request_id = sqlc.arg(request_id) AND session_id = sqlc.arg(session_id) AND status = 'pending';

-- name: ResolveSessionMoveRequest :one
UPDATE session_move_requests SET status = sqlc.arg(status), resolved_at = sqlc.arg(resolved_at),
    superseded_by = sqlc.arg(superseded_by)
WHERE request_id = sqlc.arg(request_id) AND status = 'pending'
RETURNING *;

-- name: ResolveConfirmedSessionMoveRequest :exec
UPDATE session_move_requests SET status = sqlc.arg(status), resolved_at = sqlc.arg(resolved_at),
    error_code = sqlc.arg(error_code)
WHERE move_id = sqlc.arg(move_id) AND session_id = sqlc.arg(session_id) AND status = 'confirmed';

-- name: GetExpiredSessionMoveRequest :one
SELECT * FROM session_move_requests
WHERE session_id = sqlc.arg(session_id) AND status = 'expired' AND resolved_at = sqlc.arg(resolved_at);

-- name: GetMoveProposalSessionArchive :one
SELECT archived_at FROM sessions WHERE id = ?;

-- name: HasUserQueueEntriesForMove :one
SELECT EXISTS (
    SELECT 1 FROM session_input_queue
    WHERE session_id = sqlc.arg(session_id)
      AND session_generation = (SELECT input_generation FROM sessions WHERE id = sqlc.arg(session_id))
      AND owner_kind IS NULL
      AND status IN ('queued', 'dispatching')
);
