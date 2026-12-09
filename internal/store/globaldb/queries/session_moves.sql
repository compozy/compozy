-- name: GetSessionMove :one
SELECT * FROM session_moves WHERE move_id = ?;

-- name: GetLatestSessionMove :one
SELECT * FROM session_moves
WHERE session_id = ? AND session_id <> ''
  AND (role = 'source' OR phase IN ('preparing', 'prepared', 'active'))
ORDER BY created_at DESC, move_id DESC LIMIT 1;

-- name: ListOpenSessionMoves :many
SELECT * FROM session_moves
WHERE phase NOT IN ('moved', 'active', 'aborted')
ORDER BY created_at, move_id;

-- name: GetSessionMoveRoute :one
SELECT * FROM session_move_routes WHERE move_id = ?;

-- name: GetOpenSessionMoveRequest :one
SELECT * FROM session_move_requests
WHERE session_id = ? AND status IN ('pending', 'confirmed');

-- name: InsertSessionMove :exec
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
);

-- name: InsertSessionMoveRoute :exec
INSERT INTO session_move_routes (
    move_id, protocol, source_computer_id, target_computer_id, source_session_id,
    request_fingerprint, idempotency_key, adopted, phase, attempt,
    next_attempt_at, attempts, last_error, created_at, updated_at
) VALUES (
    sqlc.arg(move_id), sqlc.arg(protocol), sqlc.arg(source_computer_id), sqlc.arg(target_computer_id),
    sqlc.arg(source_session_id), sqlc.arg(request_fingerprint), sqlc.narg(idempotency_key), sqlc.arg(adopted),
    sqlc.arg(phase), sqlc.arg(attempt), sqlc.narg(next_attempt_at), sqlc.arg(attempts),
    sqlc.arg(last_error), sqlc.arg(created_at), sqlc.arg(updated_at)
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
