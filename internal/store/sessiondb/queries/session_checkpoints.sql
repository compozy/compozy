-- name: ListSessionCheckpoints :many
WITH active AS (
    SELECT u.start_sequence, v.timestamp,
           ROW_NUMBER() OVER (ORDER BY u.start_sequence) AS checkpoint_index,
           MIN(u.start_sequence) OVER (PARTITION BY u.turn_id) AS first_sequence
    FROM transcript_entries AS u
    JOIN events AS v ON v.sequence = u.start_sequence AND v.archived = 0
    WHERE u.kind = 'user' AND u.complete = 1 AND u.message_json IS NOT NULL
)
SELECT e.message_id, e.turn_id, e.start_sequence, e.message_json, a.timestamp,
       CAST(a.checkpoint_index AS INTEGER) AS checkpoint_index,
       CAST(e.turn_id <> '' AND e.start_sequence <> a.first_sequence AS INTEGER) AS mid_turn,
       COALESCE(c.checkout_identity_json, '') AS checkout_identity_json,
       COALESCE(c.checkout_root, '') AS checkout_root, COALESCE(c.head_sha, '') AS head_sha,
       COALESCE(c.baseline_tree_oid, '') AS baseline_tree_oid, COALESCE(c.baseline_ref, '') AS baseline_ref,
       COALESCE(c.after_tree_oid, '') AS after_tree_oid, COALESCE(c.after_ref, '') AS after_ref,
       COALESCE(c.file_state, 'unavailable') AS file_state, COALESCE(c.unavailable_reason, '') AS unavailable_reason,
       COALESCE(c.skipped_paths_json, '[]') AS skipped_paths_json,
       COALESCE(c.baseline_ignore_rules_json, '[]') AS baseline_ignore_rules_json,
       COALESCE(c.files_changed, 0) AS files_changed, COALESCE(c.insertions, 0) AS insertions,
       COALESCE(c.deletions, 0) AS deletions, COALESCE(c.changed_files_json, '[]') AS changed_files_json,
       COALESCE(c.created_at, '') AS created_at, COALESCE(c.updated_at, '') AS updated_at
FROM active AS a
JOIN transcript_entries AS e ON e.start_sequence = a.start_sequence
LEFT JOIN session_checkpoints AS c
  ON c.message_id = e.message_id AND c.sequence = e.start_sequence AND c.rewound = 0
WHERE (CAST(sqlc.arg(turn_filter) AS TEXT) = '' OR
       (e.turn_id = sqlc.arg(turn_filter) AND e.start_sequence = a.first_sequence))
  AND (CAST(sqlc.arg(message_filter) AS TEXT) = '' OR e.message_id = sqlc.arg(message_filter))
  AND (CAST(sqlc.arg(search_text) AS TEXT) = '' OR EXISTS (
      SELECT 1 FROM json_each(e.message_json, '$.parts') AS part
      WHERE json_extract(part.value, '$.type') = 'text'
        AND instr(compozy_unicode_lower(json_extract(part.value, '$.text')), sqlc.arg(search_text)) > 0
  ))
  AND (CAST(sqlc.arg(before_sequence) AS INTEGER) = 0 OR e.start_sequence < sqlc.arg(before_sequence))
ORDER BY e.start_sequence DESC
LIMIT sqlc.arg(row_limit);

-- name: SaveSessionCheckpoint :execrows
INSERT INTO session_checkpoints (
    message_id, turn_id, sequence, checkout_root, checkout_identity_json, head_sha, baseline_tree_oid, baseline_ref,
    after_tree_oid, after_ref, file_state, unavailable_reason, skipped_paths_json, baseline_ignore_rules_json,
    files_changed, insertions, deletions, changed_files_json, created_at, updated_at
)
SELECT sqlc.arg(message_id), sqlc.arg(turn_id), sqlc.arg(sequence), sqlc.arg(checkout_root),
       sqlc.arg(checkout_identity_json), sqlc.arg(head_sha), sqlc.arg(baseline_tree_oid), sqlc.arg(baseline_ref), sqlc.arg(after_tree_oid),
       sqlc.arg(after_ref), sqlc.arg(file_state), sqlc.arg(unavailable_reason), sqlc.arg(skipped_paths_json),
       sqlc.arg(baseline_ignore_rules_json), sqlc.arg(files_changed), sqlc.arg(insertions),
       sqlc.arg(deletions), sqlc.arg(changed_files_json), sqlc.arg(created_at), sqlc.arg(updated_at)
WHERE EXISTS (
    SELECT 1 FROM transcript_entries AS e
    JOIN events AS v ON v.sequence = e.start_sequence AND v.archived = 0
    WHERE e.kind = 'user' AND e.complete = 1 AND e.message_id = sqlc.arg(message_id)
      AND e.turn_id = sqlc.arg(turn_id) AND e.start_sequence = sqlc.arg(sequence)
      AND NOT EXISTS (
          SELECT 1 FROM transcript_entries AS earlier
          WHERE earlier.kind = 'user' AND earlier.turn_id = e.turn_id AND earlier.turn_id <> ''
            AND earlier.complete = 1 AND earlier.start_sequence < e.start_sequence
      )
)
ON CONFLICT(message_id) DO UPDATE SET
    checkout_root = excluded.checkout_root, checkout_identity_json = excluded.checkout_identity_json,
    head_sha = excluded.head_sha,
    baseline_tree_oid = excluded.baseline_tree_oid, baseline_ref = excluded.baseline_ref,
    after_tree_oid = excluded.after_tree_oid, after_ref = excluded.after_ref,
    file_state = excluded.file_state, unavailable_reason = excluded.unavailable_reason,
    skipped_paths_json = excluded.skipped_paths_json, baseline_ignore_rules_json = excluded.baseline_ignore_rules_json,
    files_changed = excluded.files_changed, insertions = excluded.insertions, deletions = excluded.deletions,
    changed_files_json = excluded.changed_files_json, updated_at = excluded.updated_at
WHERE session_checkpoints.sequence = excluded.sequence
  AND session_checkpoints.rewound = 0 AND session_checkpoints.file_state <> 'pruned';

-- name: RewindSessionCheckpoints :exec
UPDATE session_checkpoints SET rewound = 1, updated_at = sqlc.arg(updated_at)
WHERE sequence >= sqlc.arg(from_sequence) AND rewound = 0;

-- name: ClearSessionCheckpoints :exec
DELETE FROM session_checkpoints;

-- name: ListCheckpointRefs :many
SELECT * FROM session_checkpoints
WHERE baseline_ref <> '' OR after_ref <> ''
ORDER BY sequence DESC;

-- name: ListPrunableCheckpoints :many
SELECT c.* FROM session_checkpoints AS c
WHERE c.file_state <> 'pruned' AND (c.file_state = 'ready' OR c.baseline_ref <> '' OR c.after_ref <> '')
  AND (c.rewound = 1 OR c.created_at < sqlc.arg(cutoff) OR c.sequence IN (
      SELECT live.sequence FROM session_checkpoints AS live
      WHERE live.rewound = 0 AND live.file_state = 'ready'
      ORDER BY live.sequence DESC LIMIT -1 OFFSET sqlc.arg(keep_count)
  ))
ORDER BY c.sequence DESC;

-- name: PruneSessionCheckpoint :exec
UPDATE session_checkpoints
SET file_state = 'pruned', baseline_ref = '', after_ref = '', baseline_tree_oid = '', after_tree_oid = '',
    skipped_paths_json = '[]', baseline_ignore_rules_json = '[]', updated_at = sqlc.arg(updated_at)
WHERE message_id = sqlc.arg(message_id);

-- name: CountRewoundCheckpointIDs :one
SELECT COUNT(*) FROM session_checkpoints WHERE message_id = sqlc.arg(message_id) AND rewound = 1;
