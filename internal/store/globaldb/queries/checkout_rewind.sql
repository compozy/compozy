-- name: SaveCheckoutRecovery :execrows
INSERT INTO checkout_rewind_recovery (
    idempotency_key, session_id, workspace_id, profile, request_hash, checkout_root,
    checkout_identity, source_message_id, created_directories_json,
    baseline_tree_oid, pre_restore_tree_oid, safety_ref, planned_paths_json,
    applied_paths_json, pending_path, phase, last_error, release_pending, created_at, updated_at
) VALUES (
    sqlc.arg(idempotency_key), sqlc.arg(session_id), sqlc.arg(workspace_id), sqlc.arg(profile),
    sqlc.arg(request_hash), sqlc.arg(checkout_root),
    sqlc.arg(checkout_identity), sqlc.arg(source_message_id), sqlc.arg(created_directories_json),
    sqlc.arg(baseline_tree_oid), sqlc.arg(pre_restore_tree_oid),
    sqlc.arg(safety_ref), sqlc.arg(planned_paths_json), sqlc.arg(applied_paths_json), sqlc.arg(pending_path),
    sqlc.arg(phase), sqlc.arg(last_error), sqlc.arg(release_pending), sqlc.arg(created_at), sqlc.arg(updated_at)
)
ON CONFLICT(session_id, idempotency_key) DO UPDATE SET
    checkout_identity = excluded.checkout_identity,
    source_message_id = excluded.source_message_id,
    created_directories_json = excluded.created_directories_json,
    created_at = excluded.created_at,
    pre_restore_tree_oid = excluded.pre_restore_tree_oid,
    planned_paths_json = excluded.planned_paths_json,
    applied_paths_json = excluded.applied_paths_json,
    pending_path = excluded.pending_path,
    phase = excluded.phase,
    last_error = excluded.last_error,
    release_pending = excluded.release_pending,
    updated_at = excluded.updated_at
WHERE checkout_rewind_recovery.session_id = excluded.session_id
  AND checkout_rewind_recovery.workspace_id = excluded.workspace_id
  AND checkout_rewind_recovery.profile = excluded.profile
  AND checkout_rewind_recovery.request_hash = excluded.request_hash
  AND checkout_rewind_recovery.checkout_root = excluded.checkout_root
  AND checkout_rewind_recovery.baseline_tree_oid = excluded.baseline_tree_oid
  AND checkout_rewind_recovery.safety_ref = excluded.safety_ref
  AND (checkout_rewind_recovery.phase = 'rolled_back' AND excluded.phase = 'prepared'
       OR (checkout_rewind_recovery.pre_restore_tree_oid = excluded.pre_restore_tree_oid
           AND checkout_rewind_recovery.checkout_identity = excluded.checkout_identity
           AND checkout_rewind_recovery.source_message_id = excluded.source_message_id
           AND checkout_rewind_recovery.created_at = excluded.created_at
           AND checkout_rewind_recovery.planned_paths_json = excluded.planned_paths_json
           AND (checkout_rewind_recovery.phase NOT IN ('committed', 'rolled_back')
                OR checkout_rewind_recovery.phase = excluded.phase)));

-- name: GetCheckoutRecovery :one
SELECT * FROM checkout_rewind_recovery
WHERE session_id = sqlc.arg(session_id) AND idempotency_key = sqlc.arg(idempotency_key);

-- name: ListPendingCheckoutRecoveries :many
SELECT * FROM checkout_rewind_recovery WHERE phase NOT IN ('committed', 'rolled_back')
ORDER BY checkout_root, session_id, idempotency_key;

-- name: ListPendingCheckoutRefReleases :many
SELECT * FROM checkout_rewind_recovery WHERE phase IN ('committed', 'rolled_back') AND release_pending = 1
ORDER BY checkout_root, session_id, idempotency_key;

-- name: RecordCheckoutActivity :exec
INSERT INTO session_checkout_activity (session_id, checkout_root, last_turn_at, last_write_at, read_only_proven)
VALUES (sqlc.arg(session_id), sqlc.arg(checkout_root), sqlc.arg(last_turn_at),
        sqlc.arg(last_write_at), sqlc.arg(read_only_proven))
ON CONFLICT(session_id, checkout_root) DO UPDATE SET
    last_turn_at = MAX(session_checkout_activity.last_turn_at, excluded.last_turn_at),
    last_write_at = MAX(session_checkout_activity.last_write_at, excluded.last_write_at),
    read_only_proven = CASE WHEN excluded.last_turn_at > session_checkout_activity.last_turn_at
                            THEN excluded.read_only_proven
                            WHEN excluded.last_turn_at = session_checkout_activity.last_turn_at
                            THEN MIN(session_checkout_activity.read_only_proven, excluded.read_only_proven)
                            ELSE session_checkout_activity.read_only_proven END;

-- name: OpenCheckoutWriter :exec
INSERT INTO session_checkout_writers (writer_id, session_id, checkout_root)
VALUES (sqlc.arg(writer_id), sqlc.arg(session_id), sqlc.arg(checkout_root));

-- name: ListOpenCheckoutWriters :many
SELECT * FROM session_checkout_writers ORDER BY session_id, checkout_root, writer_id;

-- name: CloseCheckoutWriter :execrows
DELETE FROM session_checkout_writers
WHERE writer_id = sqlc.arg(writer_id) AND session_id = sqlc.arg(session_id) AND checkout_root = sqlc.arg(checkout_root);

-- name: ListCheckoutActivity :many
SELECT a.session_id, a.checkout_root, a.last_turn_at,
       CAST(w.session_id IS NOT NULL AS INTEGER) AS writer_open,
       CAST(w.session_id IS NULL AND a.read_only_proven = 1 AND a.last_write_at < sqlc.arg(since_time) AS INTEGER) AS interval_read_only
FROM session_checkout_activity AS a
LEFT JOIN (SELECT DISTINCT session_id, checkout_root FROM session_checkout_writers) AS w
    ON w.session_id = a.session_id AND w.checkout_root = a.checkout_root
WHERE w.session_id IS NOT NULL OR a.last_turn_at >= sqlc.arg(since_time)
ORDER BY a.session_id, a.checkout_root;
