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
       CAST(e.turn_id <> '' AND e.start_sequence <> a.first_sequence AS INTEGER) AS mid_turn
FROM active AS a
JOIN transcript_entries AS e ON e.start_sequence = a.start_sequence
WHERE (CAST(sqlc.arg(message_filter) AS TEXT) = '' OR e.message_id = sqlc.arg(message_filter))
  AND (CAST(sqlc.arg(search_text) AS TEXT) = '' OR EXISTS (
      SELECT 1 FROM json_each(e.message_json, '$.parts') AS part
      WHERE json_extract(part.value, '$.type') = 'text'
        AND instr(compozy_unicode_lower(json_extract(part.value, '$.text')), sqlc.arg(search_text)) > 0
  ))
  AND (CAST(sqlc.arg(before_sequence) AS INTEGER) = 0 OR e.start_sequence < sqlc.arg(before_sequence))
ORDER BY e.start_sequence DESC
LIMIT sqlc.arg(row_limit);
