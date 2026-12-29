-- name: GetReplySourceEntryKey :one
SELECT transcript_entry_key FROM events
WHERE id = sqlc.arg(id) AND archived = 0 AND type IN ('agent_message', 'thought');

-- name: GetTranscriptEntryIdentity :one
SELECT entry_key, kind, logical_id, turn_id, base_message_id,
       COALESCE(message_id, '') AS message_id,
       start_sequence, updated_sequence, complete
FROM transcript_entries
WHERE entry_key = sqlc.arg(entry_key);

-- name: GetTranscriptToolEntryIdentity :one
SELECT e.entry_key, e.kind, e.logical_id, e.turn_id, e.base_message_id,
       COALESCE(e.message_id, '') AS message_id,
       e.start_sequence, e.updated_sequence, e.complete
FROM transcript_tool_routes AS r
JOIN transcript_entries AS e ON e.entry_key = r.entry_key
WHERE r.tool_key = sqlc.arg(tool_key);

-- name: GetLatestAssistantTranscriptIdentity :one
SELECT entry_key, kind, logical_id, turn_id, base_message_id,
       COALESCE(message_id, '') AS message_id,
       start_sequence, updated_sequence, complete
FROM transcript_entries
WHERE kind = sqlc.arg(kind) AND turn_id = sqlc.arg(turn_id)
ORDER BY start_sequence DESC
LIMIT 1;

-- name: GetTranscriptProjectionState :one
SELECT projection_version, generation, COALESCE(active_entry_key, '') AS active_entry_key
FROM transcript_projection_state
WHERE singleton = 1;

-- name: GetTranscriptWriteHead :one
SELECT projection_version, generation, COALESCE(active_entry_key, '') AS active_entry_key,
       CAST(COALESCE((SELECT MAX(sequence) FROM events), 0) AS INTEGER) AS last_sequence
FROM transcript_projection_state
WHERE singleton = 1;

-- name: UpdateTranscriptProjectionState :exec
UPDATE transcript_projection_state
SET projection_version = sqlc.arg(projection_version),
    generation = sqlc.arg(generation),
    active_entry_key = NULLIF(CAST(sqlc.arg(active_entry_key) AS TEXT), '')
WHERE singleton = 1;

-- name: UpsertTranscriptEntry :exec
INSERT INTO transcript_entries (
    entry_key, kind, logical_id, turn_id, base_message_id, message_id,
    start_sequence, updated_sequence, complete, message_json, event_type, marker_json, part_count,
    content_encoding
) VALUES (
    sqlc.arg(entry_key), sqlc.arg(kind), sqlc.arg(logical_id), sqlc.arg(turn_id),
    sqlc.arg(base_message_id), NULLIF(CAST(sqlc.arg(message_id) AS TEXT), ''),
    sqlc.arg(start_sequence), sqlc.arg(updated_sequence), sqlc.arg(complete),
    sqlc.narg(message_json), sqlc.arg(event_type), sqlc.narg(marker_json), sqlc.arg(part_count),
    sqlc.arg(content_encoding)
)
ON CONFLICT(entry_key) DO UPDATE SET
    logical_id = excluded.logical_id,
    turn_id = excluded.turn_id,
    base_message_id = excluded.base_message_id,
    message_id = excluded.message_id,
    updated_sequence = excluded.updated_sequence,
    complete = excluded.complete,
    message_json = excluded.message_json,
    event_type = excluded.event_type,
    marker_json = excluded.marker_json,
    part_count = excluded.part_count,
    content_encoding = excluded.content_encoding;

-- name: UpdateTranscriptEntryContents :execrows
-- An append publishes the message header only. The parts hold the tool literals.
UPDATE transcript_entries
SET updated_sequence = sqlc.arg(updated_sequence),
    complete = sqlc.arg(complete),
    message_json = sqlc.narg(message_json),
    event_type = sqlc.arg(event_type),
    marker_json = sqlc.narg(marker_json),
    part_count = sqlc.arg(part_count),
    content_encoding = 0
WHERE entry_key = sqlc.arg(entry_key);

-- name: GetTranscriptEntryPartCount :one
SELECT part_count FROM transcript_entries WHERE entry_key = sqlc.arg(entry_key);

-- name: UpsertTranscriptEntryPart :exec
INSERT INTO transcript_entry_parts (entry_key, part_index, field, sequence, content, content_encoding, updated_sequence)
VALUES (sqlc.arg(entry_key), sqlc.arg(part_index), sqlc.arg(field), sqlc.arg(sequence), sqlc.arg(content),
        sqlc.arg(content_encoding), sqlc.arg(updated_sequence))
ON CONFLICT(entry_key, part_index, field, sequence) DO UPDATE SET
    content = excluded.content,
    content_encoding = excluded.content_encoding,
    updated_sequence = excluded.updated_sequence;

-- name: ListTranscriptEntryParts :many
SELECT part_index, field, content, content_encoding, updated_sequence FROM transcript_entry_parts
WHERE entry_key = sqlc.arg(entry_key)
ORDER BY part_index, field, sequence;

-- name: ListChangedTranscriptEntryParts :many
-- Fetch the header and fields of each changed part, plus only its new text.
-- An inline entry has no rows at the delivered revision. Its first materialized
-- text includes the earlier prefix, so the reader must return a full entry.
SELECT p.part_index, p.field, p.content, p.content_encoding, p.updated_sequence FROM transcript_entry_parts AS p
WHERE p.entry_key = sqlc.arg(entry_key) AND EXISTS (
    SELECT 1 FROM transcript_entry_parts AS prior
    WHERE prior.entry_key = sqlc.arg(entry_key) AND prior.updated_sequence <= sqlc.arg(after_sequence)
) AND p.part_index IN (
    SELECT c.part_index FROM transcript_entry_parts AS c
    WHERE c.entry_key = sqlc.arg(entry_key) AND c.updated_sequence > sqlc.arg(after_sequence)
) AND (p.field != sqlc.arg(text_field) OR p.sequence > sqlc.arg(after_sequence))
ORDER BY p.part_index, p.field, p.sequence;

-- name: ListTranscriptEntryPartResult :many
-- The other parts of a long turn stay unread.
SELECT part_index, field, content, content_encoding, updated_sequence FROM transcript_entry_parts
WHERE entry_key = sqlc.arg(entry_key) AND part_index = sqlc.arg(part_index)
  AND field IN (sqlc.arg(output_field), sqlc.arg(error_field))
ORDER BY field;

-- name: DeleteTranscriptEntryParts :exec
DELETE FROM transcript_entry_parts WHERE entry_key = sqlc.arg(entry_key);

-- name: CountTranscriptMessageIDConflicts :one
SELECT COUNT(*)
FROM transcript_entries
WHERE message_id = CAST(sqlc.arg(message_id) AS TEXT) AND entry_key <> sqlc.arg(entry_key);

-- name: ListEventsForTranscriptEntry :many
SELECT id, sequence, turn_id, type, agent_name, content, archived, timestamp, content_encoding
FROM events
WHERE archived = 0 AND transcript_entry_key = sqlc.arg(transcript_entry_key)
ORDER BY sequence ASC;

-- name: ListEventsForTranscriptEntryAfter :many
SELECT id, sequence, turn_id, type, agent_name, content, archived, timestamp
FROM events
WHERE archived = 0 AND transcript_entry_key = sqlc.arg(transcript_entry_key) AND sequence > sqlc.arg(after_sequence)
ORDER BY sequence ASC;

-- name: ListTranscriptTextEventsForUpgrade :many
SELECT sequence, transcript_entry_key, content
FROM events
WHERE sequence > sqlc.arg(after_sequence)
  AND archived = 0 AND transcript_entry_key <> ''
  AND +type IN ('agent_message', 'thought')
ORDER BY sequence ASC
LIMIT sqlc.arg(row_limit);

-- name: ListTranscriptSessionPromptEventsForUpgrade :many
SELECT sequence, transcript_entry_key, content
FROM events
WHERE sequence > sqlc.arg(after_sequence)
  AND archived = 0 AND transcript_entry_key <> ''
  AND +type = 'tool_call'
  AND instr(content, 'compozy__session_prompt') > 0
ORDER BY sequence ASC
LIMIT sqlc.arg(row_limit);

-- name: UpsertTranscriptToolRoute :exec
INSERT INTO transcript_tool_routes (tool_key, entry_key)
VALUES (sqlc.arg(tool_key), sqlc.arg(entry_key))
ON CONFLICT(tool_key) DO UPDATE SET entry_key = excluded.entry_key;

-- name: ListLatestTranscriptEntries :many
SELECT entry_key, part_count, complete, message_json, start_sequence, updated_sequence, event_type, marker_json
FROM transcript_entries
WHERE message_json IS NOT NULL
ORDER BY start_sequence DESC
LIMIT sqlc.arg(row_limit);

-- name: ListLatestTranscriptConversationEntries :many
WITH recent AS (
    SELECT e.entry_key, COUNT(*) OVER () AS message_count
    FROM transcript_entries AS e
    WHERE e.kind IN ('user', 'assistant') AND e.message_json IS NOT NULL
      AND CASE WHEN e.part_count = 0 THEN EXISTS (
          SELECT 1
          FROM json_each(e.message_json, '$.parts') AS part
          WHERE json_extract(part.value, '$.type') = 'text'
            AND COALESCE(json_extract(part.value, '$.parentToolCallId'), '') = ''
            AND trim(json_extract(part.value, '$.text'), sqlc.arg(whitespace)) <> ''
      ) ELSE EXISTS (
          SELECT 1
          FROM transcript_entry_parts AS header
          JOIN transcript_entry_parts AS chunk
            ON chunk.entry_key = header.entry_key AND chunk.part_index = header.part_index
          WHERE header.entry_key = e.entry_key AND header.field = sqlc.arg(header_field)
            AND json_extract(header.content, '$.type') = 'text'
            AND COALESCE(json_extract(header.content, '$.parentToolCallId'), '') = ''
            AND chunk.field = sqlc.arg(text_field) AND trim(chunk.content, sqlc.arg(whitespace)) <> ''
      ) END
    ORDER BY e.start_sequence DESC
    LIMIT sqlc.arg(row_limit)
)
SELECT e.entry_key, e.part_count, e.complete, e.message_json, e.start_sequence, e.updated_sequence,
       e.event_type, e.marker_json, CAST(recent.message_count AS INTEGER) AS message_count
FROM recent
JOIN transcript_entries AS e ON e.entry_key = recent.entry_key
ORDER BY e.start_sequence DESC;

-- name: ListTranscriptSearchCandidates :many
SELECT entry_key, kind, part_count, complete, message_json, start_sequence, turn_id
FROM transcript_entries
WHERE message_json IS NOT NULL AND start_sequence > sqlc.arg(after_sequence)
ORDER BY start_sequence ASC
LIMIT sqlc.arg(row_limit);

-- name: ListTranscriptOutlineCandidates :many
-- Reply columns stop before message_json: a later column makes SQLite walk the complete inline reply.
SELECT e.message_json, e.start_sequence, e.turn_id,
       CAST(COALESCE(r.entry_key, '') AS TEXT) AS reply_entry_key,
       CAST(COALESCE(r.updated_sequence, 0) AS INTEGER) AS reply_updated_sequence,
       CAST(COALESCE((SELECT v.timestamp FROM events AS v WHERE v.sequence = e.start_sequence), '') AS TEXT) AS at
FROM transcript_entries AS e
LEFT JOIN transcript_entries AS r ON r.entry_key = (
    SELECT candidate.entry_key FROM transcript_entries AS candidate
    WHERE candidate.kind = 'assistant' AND candidate.turn_id = e.turn_id AND candidate.message_json IS NOT NULL
    ORDER BY candidate.start_sequence DESC LIMIT 1
)
WHERE e.kind = 'user' AND e.message_json IS NOT NULL AND e.start_sequence > sqlc.arg(after_sequence)
ORDER BY e.start_sequence ASC
LIMIT sqlc.arg(row_limit);

-- name: GetTranscriptEntryMessage :one
SELECT message_json, part_count FROM transcript_entries WHERE entry_key = sqlc.arg(entry_key);

-- name: ListTranscriptEntryPartHeaders :many
-- Each step seeks the next part, so the walk does not visit the text chunks. A part without exactly one header has empty text.
WITH RECURSIVE parts(part_index) AS (
  SELECT MIN(p.part_index) FROM transcript_entry_parts AS p WHERE p.entry_key = sqlc.arg(entry_key)
  UNION ALL
  SELECT (SELECT MIN(n.part_index) FROM transcript_entry_parts AS n
          WHERE n.entry_key = sqlc.arg(entry_key) AND n.part_index > parts.part_index)
  FROM parts WHERE parts.part_index IS NOT NULL
)
SELECT CAST(parts.part_index AS INTEGER) AS part_index,
       CAST(COALESCE((SELECT CASE COUNT(*) WHEN 1 THEN MAX(h.content) END FROM transcript_entry_parts AS h
                      WHERE h.entry_key = sqlc.arg(entry_key) AND h.part_index = parts.part_index
                        AND h.field = sqlc.arg(header_field)), '') AS TEXT) AS header
FROM parts WHERE parts.part_index IS NOT NULL
ORDER BY parts.part_index;

-- name: ListTranscriptEntryTextChunks :many
SELECT sequence, content FROM transcript_entry_parts
WHERE entry_key = sqlc.arg(entry_key) AND part_index = sqlc.arg(part_index) AND field = sqlc.arg(text_field)
  AND sequence > sqlc.arg(after_sequence)
ORDER BY sequence ASC
LIMIT sqlc.arg(row_limit);

-- name: ListTranscriptEntriesBefore :many
SELECT t.entry_key, t.part_count, t.complete, t.message_json, t.start_sequence, t.updated_sequence, t.event_type, t.marker_json
FROM transcript_entries AS t
WHERE t.message_json IS NOT NULL AND t.start_sequence < sqlc.arg(before_sequence)
UNION ALL
-- Negative bounds select the event assignment by its unique sequence, independent of turn boundaries.
SELECT e.entry_key, e.part_count, e.complete, e.message_json, e.start_sequence, e.updated_sequence, e.event_type, e.marker_json
FROM events AS v JOIN transcript_entries AS e ON e.entry_key = v.transcript_entry_key
WHERE sqlc.arg(before_sequence) < 0 AND v.sequence = -sqlc.arg(before_sequence)
  AND v.archived = 0 AND e.message_json IS NOT NULL
ORDER BY 5 DESC
LIMIT sqlc.arg(row_limit);

-- name: ListTranscriptEntriesThrough :many
SELECT entry_key, kind, logical_id, turn_id, base_message_id, message_id,
       part_count, complete, message_json, start_sequence, updated_sequence, event_type, marker_json
FROM transcript_entries
WHERE message_json IS NOT NULL
  AND start_sequence <= sqlc.arg(through_start)
ORDER BY start_sequence DESC
LIMIT sqlc.arg(row_limit);

-- name: ListTranscriptEntryEventsThrough :many
SELECT id, sequence, turn_id, type, agent_name, content, archived, timestamp, content_encoding
FROM events
WHERE archived = 0 AND transcript_entry_key = sqlc.arg(entry_key) AND sequence <= sqlc.arg(through_sequence)
ORDER BY sequence ASC;

-- name: LastReplyRevision :one
SELECT e.sequence
FROM events AS e
JOIN transcript_entries AS t ON t.entry_key = e.transcript_entry_key
WHERE e.archived = 0 AND e.type = 'agent_message'
  AND t.kind = 'assistant' AND t.complete = 1 AND t.message_json IS NOT NULL
  AND CASE WHEN json_valid(e.content) = 0 THEN trim(e.content, sqlc.arg(whitespace)) <> ''
    WHEN json_type(e.content) = 'null' THEN 0
    WHEN json_type(e.content) = 'object' THEN
    trim(COALESCE(json_extract(e.content, '$.text'), json_extract(e.content, '$.Text'), ''), sqlc.arg(whitespace)) <> ''
    AND trim(COALESCE(json_extract(e.content, '$.parent_tool_call_id'), '')) = ''
    ELSE trim(e.content, sqlc.arg(whitespace)) <> '' END
ORDER BY e.sequence DESC LIMIT 1;

-- name: CountTranscriptEntriesThrough :one
SELECT COUNT(*)
FROM transcript_entries
WHERE message_json IS NOT NULL AND start_sequence <= sqlc.arg(through_sequence)
  AND updated_sequence <= sqlc.arg(through_sequence);

-- name: ListTranscriptChanges :many
SELECT e.entry_key, e.part_count, e.complete, e.message_json, e.start_sequence, e.updated_sequence, e.event_type, e.marker_json
FROM transcript_entries AS e
WHERE e.message_json IS NOT NULL
  AND e.updated_sequence IN (
    SELECT DISTINCT c.updated_sequence
    FROM transcript_entries AS c
    WHERE c.message_json IS NOT NULL AND c.updated_sequence > sqlc.arg(after_sequence)
    ORDER BY c.updated_sequence ASC
    LIMIT sqlc.arg(sequence_limit)
  )
ORDER BY e.updated_sequence ASC, e.start_sequence ASC;

-- name: ListTranscriptCostEntryKeysForUpgrade :many
SELECT DISTINCT transcript_entry_key FROM events
WHERE archived = 0 AND transcript_entry_key != '' AND json_valid(content)
  AND json_type(content, '$.usage.ReportedCostAmount') IN ('real', 'integer');

-- name: ListTranscriptMCPChangedEntryKeysForUpgrade :many
SELECT DISTINCT transcript_entry_key FROM events
WHERE archived = 0 AND transcript_entry_key <> '' AND type = 'session.mcp_changed';

-- name: ListTranscriptToolAndPermissionEntryKeysForUpgrade :many
SELECT sequence, transcript_entry_key, type, content
FROM events
WHERE sequence > sqlc.arg(after_sequence)
  AND archived = 0 AND transcript_entry_key <> ''
  AND +type IN ('tool_call', 'tool_result', 'permission')
ORDER BY sequence ASC
LIMIT sqlc.arg(row_limit);

-- name: ListTranscriptTerminalTools :many
SELECT CAST(json_extract(h.content, '$.toolCallId') AS TEXT) AS call_id,
       CAST(json_extract(h.content, '$.toolOutcome') AS TEXT) AS outcome
FROM transcript_entry_parts AS h
WHERE h.entry_key = sqlc.arg(entry_key) AND h.field = sqlc.arg(header_field)
  AND json_extract(h.content, '$.toolOutcome') IS NOT NULL
UNION ALL
SELECT CAST(json_extract(part.value, '$.toolCallId') AS TEXT) AS call_id,
       CAST(json_extract(part.value, '$.toolOutcome') AS TEXT) AS outcome
FROM transcript_entries AS e, json_each(e.message_json, '$.parts') AS part
WHERE e.entry_key = sqlc.arg(entry_key) AND e.part_count = 0
  AND json_extract(part.value, '$.toolOutcome') IS NOT NULL;

-- name: LastTranscriptUpdate :one
SELECT CAST(COALESCE(MAX(updated_sequence), 0) AS INTEGER) AS last_sequence FROM transcript_entries;

-- name: ListFinishedTranscriptEntries :many
-- Whole groups keep an updated_sequence that several entries share on one page.
SELECT e.entry_key, e.kind, e.part_count, e.start_sequence, e.updated_sequence,
       CAST(COALESCE((
           SELECT v.timestamp FROM events AS v WHERE v.sequence <= e.start_sequence
           ORDER BY v.sequence DESC LIMIT 1
       ), '') AS TEXT) AS at
FROM transcript_entries AS e
WHERE e.complete = 1 AND e.kind IN ('user', 'assistant')
  AND e.updated_sequence IN (
    SELECT DISTINCT c.updated_sequence
    FROM transcript_entries AS c
    WHERE c.complete = 1 AND c.kind IN ('user', 'assistant') AND c.updated_sequence > sqlc.arg(after_sequence)
    ORDER BY c.updated_sequence ASC
    LIMIT sqlc.arg(sequence_limit)
  )
ORDER BY e.updated_sequence ASC, e.start_sequence ASC;

-- name: GetTranscriptDetailEntry :one
SELECT entry_key, start_sequence, updated_sequence, message_json, part_count
FROM transcript_entries
WHERE message_id = CAST(sqlc.arg(message_id) AS TEXT) AND message_json IS NOT NULL;

-- name: ListTranscriptDetailFields :many
SELECT part_index, field, content, content_encoding, updated_sequence
FROM transcript_entry_parts
WHERE entry_key = sqlc.arg(entry_key) AND part_index = sqlc.arg(part_index)
ORDER BY field, sequence;
