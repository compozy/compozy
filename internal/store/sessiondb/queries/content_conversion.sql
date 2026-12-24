-- The size check comes before content_encoding: SQLite reads the columns after a long
-- content only by walking all of its pages, and the length is in the row header.

-- name: ListConvertibleEvents :many
SELECT sequence, CAST(octet_length(content) AS INTEGER) AS size
FROM events
WHERE sequence > sqlc.arg(after_sequence)
  AND +type IN ('tool_call', 'tool_result')
  AND octet_length(content) >= CAST(sqlc.arg(min_bytes) AS INTEGER)
  AND content_encoding = 0
ORDER BY sequence
LIMIT sqlc.arg(row_limit);

-- name: GetStoredEventContent :one
SELECT content, content_encoding FROM events WHERE sequence = sqlc.arg(sequence);

-- name: ReferenceEventContent :exec
UPDATE events SET content = sqlc.arg(content), content_encoding = 1 WHERE sequence = sqlc.arg(sequence);

-- name: ListConvertibleTranscriptEntries :many
SELECT start_sequence, CAST(octet_length(message_json) AS INTEGER) AS size
FROM transcript_entries
WHERE start_sequence > sqlc.arg(after_sequence)
  AND kind = sqlc.arg(kind)
  AND message_json IS NOT NULL
  AND octet_length(message_json) >= CAST(sqlc.arg(min_bytes) AS INTEGER)
  AND content_encoding = 0
ORDER BY start_sequence
LIMIT sqlc.arg(row_limit);

-- name: GetStoredTranscriptEntryContent :one
SELECT CAST(COALESCE(message_json, '') AS TEXT) AS message_json, content_encoding
FROM transcript_entries WHERE start_sequence = sqlc.arg(start_sequence);

-- name: ReferenceTranscriptEntryContent :exec
UPDATE transcript_entries SET message_json = sqlc.arg(message_json), content_encoding = 1
WHERE start_sequence = sqlc.arg(start_sequence);

-- name: ListConvertibleTranscriptParts :many
SELECT entry_key, part_index, field, sequence, CAST(octet_length(content) AS INTEGER) AS size
FROM transcript_entry_parts
WHERE (entry_key, part_index, field, sequence) >
      (CAST(sqlc.arg(after_entry_key) AS TEXT), CAST(sqlc.arg(after_part_index) AS INTEGER),
       CAST(sqlc.arg(after_field) AS INTEGER), CAST(sqlc.arg(after_sequence) AS INTEGER))
  AND field >= sqlc.arg(first_field) AND field <= sqlc.arg(last_field)
  AND octet_length(content) >= CAST(sqlc.arg(min_bytes) AS INTEGER)
  AND content_encoding = 0
ORDER BY entry_key, part_index, field, sequence
LIMIT sqlc.arg(row_limit);

-- name: GetStoredTranscriptPartContent :one
SELECT content, content_encoding FROM transcript_entry_parts
WHERE entry_key = sqlc.arg(entry_key) AND part_index = sqlc.arg(part_index)
  AND field = sqlc.arg(field) AND sequence = sqlc.arg(sequence);

-- name: ReferenceTranscriptPartContent :exec
UPDATE transcript_entry_parts SET content = sqlc.arg(content), content_encoding = 1
WHERE entry_key = sqlc.arg(entry_key) AND part_index = sqlc.arg(part_index)
  AND field = sqlc.arg(field) AND sequence = sqlc.arg(sequence);
