-- name: InitializeTranscriptProjectionState :exec
INSERT OR IGNORE INTO transcript_projection_state (
    singleton, projection_version, generation, active_entry_key
) VALUES (1, sqlc.arg(projection_version), 0, NULL);

-- name: UpsertTokenUsage :exec
INSERT INTO token_usage (
    turn_id, input_tokens, output_tokens, total_tokens, thought_tokens,
    cache_read_tokens, cache_write_tokens, context_used, context_size,
    cost_amount, reported_cost_amount, cost_currency, timestamp
) VALUES (
    sqlc.arg(turn_id), sqlc.narg(input_tokens), sqlc.narg(output_tokens),
    sqlc.narg(total_tokens), sqlc.narg(thought_tokens), sqlc.narg(cache_read_tokens),
    sqlc.narg(cache_write_tokens), sqlc.narg(context_used), sqlc.narg(context_size),
    sqlc.narg(cost_amount), sqlc.narg(reported_cost_amount), sqlc.narg(cost_currency), sqlc.arg(timestamp)
)
ON CONFLICT(turn_id) DO UPDATE SET
    input_tokens = COALESCE(excluded.input_tokens, token_usage.input_tokens),
    output_tokens = COALESCE(excluded.output_tokens, token_usage.output_tokens),
    total_tokens = COALESCE(excluded.total_tokens, token_usage.total_tokens),
    thought_tokens = COALESCE(excluded.thought_tokens, token_usage.thought_tokens),
    cache_read_tokens = COALESCE(excluded.cache_read_tokens, token_usage.cache_read_tokens),
    cache_write_tokens = COALESCE(excluded.cache_write_tokens, token_usage.cache_write_tokens),
    context_used = COALESCE(excluded.context_used, token_usage.context_used),
    context_size = COALESCE(excluded.context_size, token_usage.context_size),
    cost_amount = COALESCE(excluded.cost_amount, token_usage.cost_amount),
    reported_cost_amount = COALESCE(excluded.reported_cost_amount, token_usage.reported_cost_amount),
    cost_currency = COALESCE(excluded.cost_currency, token_usage.cost_currency),
    timestamp = excluded.timestamp;

-- name: UpsertTokenSnapshot :exec
INSERT INTO token_usage (
    turn_id, input_tokens, output_tokens, total_tokens, thought_tokens,
    cache_read_tokens, cache_write_tokens, context_used, context_size,
    cost_amount, reported_cost_amount, cost_currency, timestamp
) VALUES (
    sqlc.arg(turn_id), sqlc.narg(input_tokens), sqlc.narg(output_tokens),
    sqlc.narg(total_tokens), sqlc.narg(thought_tokens), sqlc.narg(cache_read_tokens),
    sqlc.narg(cache_write_tokens), sqlc.narg(context_used), sqlc.narg(context_size),
    sqlc.narg(cost_amount), sqlc.narg(reported_cost_amount), sqlc.narg(cost_currency), sqlc.arg(timestamp)
)
ON CONFLICT(turn_id) DO UPDATE SET
    input_tokens = excluded.input_tokens,
    output_tokens = excluded.output_tokens,
    total_tokens = excluded.total_tokens,
    thought_tokens = excluded.thought_tokens,
    cache_read_tokens = excluded.cache_read_tokens,
    cache_write_tokens = excluded.cache_write_tokens,
    context_used = COALESCE(excluded.context_used, token_usage.context_used),
    context_size = COALESCE(excluded.context_size, token_usage.context_size),
    cost_amount = COALESCE(excluded.cost_amount, token_usage.cost_amount),
    reported_cost_amount = COALESCE(excluded.reported_cost_amount, token_usage.reported_cost_amount),
    cost_currency = COALESCE(excluded.cost_currency, token_usage.cost_currency),
    timestamp = excluded.timestamp;

-- name: ListTokenUsage :many
SELECT turn_id, input_tokens, output_tokens, total_tokens, thought_tokens,
       cache_read_tokens, cache_write_tokens, context_used, context_size,
       cost_amount, reported_cost_amount, cost_currency, timestamp
FROM token_usage
ORDER BY timestamp ASC, turn_id ASC;

-- name: InsertHookRun :exec
INSERT INTO hook_runs (
    id, hook_name, event, source, mode, duration_ns, outcome, dispatch_depth,
    patch_applied, error, required, recorded_at
) VALUES (
    sqlc.arg(id), sqlc.arg(hook_name), sqlc.arg(event), sqlc.arg(source),
    sqlc.arg(mode), sqlc.arg(duration_ns), sqlc.arg(outcome), sqlc.arg(dispatch_depth),
    sqlc.narg(patch_applied), sqlc.narg(error), sqlc.arg(required), sqlc.arg(recorded_at)
);

-- name: MaxEventSequence :one
SELECT CAST(COALESCE(MAX(sequence), 0) AS INTEGER) FROM events;

-- name: MaxActiveEventSequence :one
SELECT CAST(COALESCE(MAX(sequence), 0) AS INTEGER) FROM events WHERE archived = 0;

-- name: MaxActiveConversationEventSequence :one
-- A background MCP summary refresh carries no conversation content.
SELECT CAST(COALESCE(MAX(sequence), 0) AS INTEGER) FROM events
WHERE archived = 0 AND type <> 'session.mcp_changed';

-- name: EventWindowSequences :one
-- The type index reads one row per matching event. The timestamp index reads every row in the
-- window to test its type, and a window usually covers the whole session.
SELECT CAST(COALESCE(MIN(sequence), 0) AS INTEGER) AS first_sequence,
       CAST(COALESCE(MAX(sequence), 0) AS INTEGER) AS last_sequence
FROM events INDEXED BY idx_events_type
WHERE type = sqlc.arg(event_type)
  AND timestamp >= sqlc.arg(since) AND timestamp < sqlc.arg(until);

-- name: GetEventByID :one
SELECT id, sequence, turn_id, type, agent_name, content, archived, timestamp, content_encoding
FROM events
WHERE id = sqlc.arg(id);

-- name: InsertEvent :exec
INSERT INTO events (
    id, sequence, turn_id, type, agent_name, content, archived, timestamp, transcript_entry_key,
    content_encoding
) VALUES (
    sqlc.arg(id), sqlc.arg(sequence), sqlc.arg(turn_id), sqlc.arg(type),
    sqlc.arg(agent_name), sqlc.arg(content), sqlc.arg(archived), sqlc.arg(timestamp),
    sqlc.arg(transcript_entry_key), sqlc.arg(content_encoding)
);

-- name: ArchiveEventRange :execrows
UPDATE events
SET archived = 1
WHERE archived = 0
  AND sequence >= sqlc.arg(from_sequence)
  AND sequence <= sqlc.arg(to_sequence);

-- name: ArchiveRewindSuffix :execrows
-- A delayed marker belongs to the selected answer, even if its own sequence follows the cut.
UPDATE events
SET archived = 1
WHERE archived = 0 AND sequence >= sqlc.arg(cut)
  AND (type <> 'session_reply_sent' OR NOT EXISTS (
    SELECT 1 FROM transcript_entries AS e
    WHERE e.entry_key = events.transcript_entry_key AND e.start_sequence < sqlc.arg(cut)
  ));

-- name: ClearHookRuns :exec
DELETE FROM hook_runs;

-- name: ClearTokenUsage :exec
DELETE FROM token_usage;

-- name: ClearTranscriptToolRoutes :exec
DELETE FROM transcript_tool_routes;

-- name: ClearTranscriptEntries :exec
DELETE FROM transcript_entries;

-- name: ClearEvents :exec
DELETE FROM events;

-- name: AdvanceTranscriptProjectionGeneration :exec
UPDATE transcript_projection_state
SET generation = generation + 1,
    active_entry_key = CASE WHEN EXISTS (
        SELECT 1 FROM transcript_entries WHERE entry_key = active_entry_key
    ) THEN active_entry_key ELSE NULL END
WHERE singleton = 1;

-- name: GetConversationRewindTarget :one
SELECT kind, message_id, start_sequence, complete, message_json
FROM transcript_entries
WHERE message_id = sqlc.arg(message_id)
  AND EXISTS (
    SELECT 1 FROM events
    WHERE events.sequence = transcript_entries.start_sequence
      AND events.archived = 0
  );

-- name: GetTranscriptUserAnchor :one
SELECT kind, message_id, turn_id, start_sequence, complete
FROM transcript_entries
WHERE message_id = sqlc.arg(message_id)
  AND EXISTS (
    SELECT 1 FROM events
    WHERE events.sequence = transcript_entries.start_sequence
      AND events.archived = 0
  );

-- name: CountRewindImpact :one
SELECT COUNT(DISTINCT CASE WHEN e.kind = 'user' THEN NULLIF(e.turn_id, '') END)
       + COUNT(CASE WHEN e.kind = 'user' AND e.turn_id = '' THEN 1 END) AS discarded_turns,
       COUNT(*) AS discarded_messages
FROM transcript_entries AS e
JOIN events AS v ON v.sequence = e.start_sequence AND v.archived = 0
WHERE e.start_sequence >= sqlc.arg(from_sequence)
  -- A stop can precede assistant text in the same entry. Exclude only projections
  -- that hold nothing but stops or background MCP summary refreshes.
  AND (e.kind = 'user' OR EXISTS (
    SELECT 1 FROM events AS ev
    WHERE ev.transcript_entry_key = e.entry_key AND ev.archived = 0
      AND ev.type NOT IN ('session.stop_escalated', 'session_stopped', 'session.mcp_changed')
  ))
  AND e.message_json IS NOT NULL AND e.kind IN ('user', 'assistant');

-- name: UpsertConversationRewindState :exec
INSERT INTO conversation_rewind_state (
    singleton, target_message_id, covered_through_sequence, messages_json, updated_at
) VALUES (
    1, sqlc.arg(target_message_id), sqlc.arg(covered_through_sequence),
    sqlc.arg(messages_json), sqlc.arg(updated_at)
)
ON CONFLICT(singleton) DO UPDATE SET
    target_message_id = excluded.target_message_id,
    covered_through_sequence = excluded.covered_through_sequence,
    messages_json = excluded.messages_json,
    baseline_stale = 0,
    updated_at = excluded.updated_at;

-- name: GetConversationRewindState :one
SELECT target_message_id, covered_through_sequence, messages_json, updated_at, baseline_stale
FROM conversation_rewind_state
WHERE singleton = 1;

-- name: GetConversationRewindReceipt :one
SELECT * FROM conversation_rewind_receipts
WHERE idempotency_key = sqlc.arg(idempotency_key);

-- name: HasUnauditedRewind :one
SELECT EXISTS (
    SELECT 1 FROM conversation_rewind_receipts AS receipt
    WHERE NOT EXISTS (
        SELECT 1 FROM events
        WHERE events.id = 'rewind:' || receipt.idempotency_key
    )
);

-- name: HasUnfinalizedRewind :one
SELECT EXISTS (
    SELECT 1 FROM conversation_rewind_receipts WHERE finalized = 0
);

-- name: GetPendingConversationRewind :one
SELECT * FROM conversation_rewind_receipts
WHERE finalized = 0
ORDER BY transcript_epoch, idempotency_key
LIMIT 1;

-- name: FinalizeConversationRewind :execrows
UPDATE conversation_rewind_receipts
SET finalized = 1, final_generation = sqlc.arg(final_generation), final_max_sequence = sqlc.arg(final_max_sequence)
WHERE idempotency_key = sqlc.arg(idempotency_key)
  AND (finalized = 0 OR (final_generation = sqlc.arg(final_generation) AND final_max_sequence = sqlc.arg(final_max_sequence)));

-- name: InsertConversationRewindReceipt :exec
INSERT INTO conversation_rewind_receipts (
    idempotency_key, request_hash, target_message_id,
    archived_from_sequence, archived_to_sequence, archived_event_count,
    generation, max_sequence, transcript_epoch, draft_text, created_at,
    discarded_turns, discarded_messages, stopped_active_turn,
    files_restored, restore_plan_digest, restored_files_json
) VALUES (
    sqlc.arg(idempotency_key), sqlc.arg(request_hash), sqlc.arg(target_message_id),
    sqlc.arg(archived_from_sequence), sqlc.arg(archived_to_sequence),
    sqlc.arg(archived_event_count), sqlc.arg(generation), sqlc.arg(max_sequence),
    sqlc.arg(transcript_epoch),
    sqlc.arg(draft_text), sqlc.arg(created_at),
    sqlc.arg(discarded_turns), sqlc.arg(discarded_messages), sqlc.arg(stopped_active_turn),
    sqlc.arg(files_restored), sqlc.arg(restore_plan_digest), sqlc.arg(restored_files_json)
);

-- name: ClearConversationRewindState :exec
DELETE FROM conversation_rewind_state;

-- name: ClearConversationRewindReceipts :exec
DELETE FROM conversation_rewind_receipts;

-- name: CountTranscriptEntriesCrossingCut :one
WITH bounds AS (SELECT CAST(sqlc.arg(from_sequence) AS INTEGER) AS cut_from,
                      CAST(sqlc.arg(to_sequence) AS INTEGER) AS cut_to)
SELECT COUNT(*) FROM transcript_entries AS e, bounds
WHERE e.entry_key IN (
    SELECT DISTINCT transcript_entry_key FROM events
    WHERE archived = 0 AND sequence BETWEEN bounds.cut_from AND bounds.cut_to
  )
  AND EXISTS (SELECT 1 FROM events WHERE transcript_entry_key = e.entry_key AND archived = 0
              AND (sequence < bounds.cut_from OR sequence > bounds.cut_to));

-- name: DeleteTranscriptToolRoutesInRange :exec
DELETE FROM transcript_tool_routes WHERE entry_key IN (
 SELECT entry_key FROM transcript_entries
 WHERE start_sequence BETWEEN sqlc.arg(from_sequence) AND sqlc.arg(to_sequence)
);

-- name: DeleteTranscriptEntriesInRange :exec
DELETE FROM transcript_entries
WHERE start_sequence BETWEEN sqlc.arg(from_sequence) AND sqlc.arg(to_sequence);

-- name: MinActiveEventSequence :one
SELECT CAST(COALESCE(MIN(sequence), 0) AS INTEGER) FROM events WHERE archived = 0;

-- name: RefreshConversationRewindBaseline :execrows
UPDATE conversation_rewind_state
SET messages_json = sqlc.arg(messages_json), baseline_stale = 0, updated_at = sqlc.arg(updated_at)
WHERE singleton = 1 AND covered_through_sequence = sqlc.arg(covered_through_sequence);

-- name: ListRewindCrossingEntries :many
SELECT e.entry_key
FROM transcript_entries AS e
WHERE e.start_sequence < sqlc.arg(cut)
  AND e.updated_sequence >= sqlc.arg(cut)
  AND EXISTS (
    SELECT 1 FROM events AS v
    WHERE v.transcript_entry_key = e.entry_key AND v.archived = 0 AND v.sequence >= sqlc.arg(cut)
      AND v.type <> 'session_reply_sent'
  )
ORDER BY e.start_sequence
LIMIT 2;

-- name: DeleteTranscriptToolRoutesForEntry :exec
DELETE FROM transcript_tool_routes WHERE entry_key = sqlc.arg(entry_key);

-- name: SummarizeRecentEventContent :many
-- The inner query reads stored lengths from row headers. It does not read payload or overflow pages.
SELECT kind, COUNT(*) AS row_count, CAST(COALESCE(SUM(size), 0) AS INTEGER) AS size_bytes
FROM (
    SELECT CAST(substr(type, 1, 64) AS TEXT) AS kind, octet_length(content) AS size
    FROM events
    ORDER BY rowid DESC
    LIMIT sqlc.arg(row_limit)
)
GROUP BY kind;

-- name: HasEventsBeyond :one
SELECT EXISTS(SELECT 1 FROM events LIMIT 1 OFFSET sqlc.arg(row_limit));
