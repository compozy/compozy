package sessiondb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb/sqlcgen"
	"github.com/compozy/compozy/internal/transcript"
)

var (
	_ transcript.ToolPartReader = (*SessionDB)(nil)
	_ transcript.ToolPartReader = (*ReadOnlySessionDB)(nil)
	_ transcript.ToolPartReader = (*readOnlyPoolLease)(nil)
)

// TranscriptToolPart reads one tool call of the transcript projection.
func (s *SessionDB) TranscriptToolPart(
	ctx context.Context, toolCallID string, accept func(transcript.UIMessagePart) bool,
) (transcript.UIMessagePart, bool, error) {
	if s == nil || s.db == nil {
		return transcript.UIMessagePart{}, false, errors.New("store: session database is required")
	}
	s.acceptMu.RLock()
	defer s.acceptMu.RUnlock()
	if s.state.Load() != sessionStateOpen {
		return transcript.UIMessagePart{}, false, store.ErrClosed
	}
	return queryTranscriptToolPart(ctx, s.readDB, toolCallID, accept)
}

// TranscriptToolPart reads one tool call without a live writer.
func (s *ReadOnlySessionDB) TranscriptToolPart(
	ctx context.Context, toolCallID string, accept func(transcript.UIMessagePart) bool,
) (transcript.UIMessagePart, bool, error) {
	if s == nil || s.db == nil {
		return transcript.UIMessagePart{}, false, errors.New("store: read-only session database is required")
	}
	return queryTranscriptToolPart(ctx, s.db, toolCallID, accept)
}

func (l *readOnlyPoolLease) TranscriptToolPart(
	ctx context.Context, toolCallID string, accept func(transcript.UIMessagePart) bool,
) (transcript.UIMessagePart, bool, error) {
	if l == nil || l.entry == nil || l.entry.recorder == nil {
		return transcript.UIMessagePart{}, false, errors.New("store: read-only pool lease recorder is required")
	}
	reader, ok := l.entry.recorder.(transcript.ToolPartReader)
	if !ok {
		return transcript.UIMessagePart{}, false, errors.New("store: pooled recorder has no tool call reads")
	}
	return reader.TranscriptToolPart(ctx, toolCallID, accept)
}

func queryTranscriptToolPart(
	ctx context.Context, db *sql.DB, toolCallID string, accept func(transcript.UIMessagePart) bool,
) (transcript.UIMessagePart, bool, error) {
	return queryProjectedTool(ctx, db, func(tx *sql.Tx, _ int64) (transcript.UIMessagePart, bool, error) {
		return transcriptToolPart(ctx, tx, toolCallID, accept)
	})
}

func queryProjectedTool[T any](
	ctx context.Context, db *sql.DB, read func(*sql.Tx, int64) (T, bool, error),
) (result T, found bool, err error) {
	var zero T
	if ctx == nil {
		return zero, false, errors.New("store: transcript tool call context is required")
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return zero, false, fmt.Errorf("store: begin transcript tool call read: %w", err)
	}
	defer func() {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			joinSessionCleanupError(&err, fmt.Errorf("store: close transcript tool call read: %w", rollbackErr))
		}
	}()
	state, err := loadProjectionState(ctx, tx)
	if err != nil {
		return zero, false, err
	}
	result, found, err = read(tx, state.Generation)
	if err != nil {
		return zero, false, err
	}
	if err := commitTranscriptRead(ctx, tx); err != nil {
		return zero, false, fmt.Errorf("store: commit transcript tool call read: %w", err)
	}
	return result, found, nil
}

func transcriptToolPart(
	ctx context.Context, tx *sql.Tx, toolCallID string, accept func(transcript.UIMessagePart) bool,
) (transcript.UIMessagePart, bool, error) {
	queries := sqlcgen.New(tx)
	latest, err := queries.GetTranscriptToolEntryIdentity(ctx, toolCallID)
	if errors.Is(err, sql.ErrNoRows) {
		return transcript.UIMessagePart{}, false, nil
	}
	if err != nil {
		return transcript.UIMessagePart{}, false, fmt.Errorf("store: find transcript tool call: %w", err)
	}
	part, found, err := entryToolPart(ctx, queries, latest.EntryKey, toolCallID)
	if err != nil {
		return transcript.UIMessagePart{}, false, err
	}
	if found && accept(part) {
		return part, true, nil
	}
	earlier, err := earlierToolEntries(ctx, tx, latest.EntryKey, toolCallID)
	if err != nil {
		return transcript.UIMessagePart{}, false, err
	}
	for _, key := range earlier {
		part, found, err := entryToolPart(ctx, queries, key, toolCallID)
		if err != nil {
			return transcript.UIMessagePart{}, false, err
		}
		if found && accept(part) {
			return part, true, nil
		}
	}
	return transcript.UIMessagePart{}, false, nil
}

// earlierToolEntriesQuery finds the entries that a tool route no longer names, because a route keeps
// only the latest entry of a tool call ID.
//
// dynamic-sql: it shares the tool key of idx_events_tool_call with the trace. All values stay bound.
const earlierToolEntriesQuery = `SELECT t.entry_key FROM transcript_entries AS t
WHERE t.message_json IS NOT NULL AND t.entry_key <> ? AND EXISTS (
  SELECT 1 FROM events AS e
  WHERE e.transcript_entry_key = t.entry_key AND ` + traceToolKey + ` = ?
    AND e.type IN ('tool_call', 'tool_result') AND e.archived = 0
)
ORDER BY t.start_sequence DESC`

func earlierToolEntries(
	ctx context.Context, tx *sql.Tx, latestKey, toolCallID string,
) (keys []string, err error) {
	rows, err := tx.QueryContext(ctx, earlierToolEntriesQuery, latestKey, toolCallID)
	if err != nil {
		return nil, fmt.Errorf("store: query earlier transcript tool calls: %w", err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("store: close earlier transcript tool calls: %w", closeErr))
		}
	}()
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, fmt.Errorf("store: scan earlier transcript tool call: %w", err)
		}
		keys = append(keys, key)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate earlier transcript tool calls: %w", err)
	}
	return keys, nil
}

func entryToolPart(
	ctx context.Context, queries *sqlcgen.Queries, key, toolCallID string,
) (transcript.UIMessagePart, bool, error) {
	row, err := queries.GetTranscriptEntryMessage(ctx, key)
	if err != nil {
		return transcript.UIMessagePart{}, false, fmt.Errorf("store: read transcript entry %q: %w", key, err)
	}
	if !row.MessageJson.Valid {
		return transcript.UIMessagePart{}, false, nil
	}
	if row.PartCount == 0 {
		// An entry of an older release holds its parts in the message.
		message, err := projectedMessage{key: key, raw: row.MessageJson}.decode(ctx, queries)
		if err != nil {
			return transcript.UIMessagePart{}, false, err
		}
		index := transcript.ToolPartIndex(message.Parts, toolCallID)
		if index < 0 {
			return transcript.UIMessagePart{}, false, nil
		}
		return message.Parts[index], true, nil
	}
	parts, err := projectedPartHeaders(ctx, queries, key, row.PartCount)
	if err != nil {
		return transcript.UIMessagePart{}, false, err
	}
	index := transcript.ToolPartIndex(parts, toolCallID)
	if index < 0 {
		return transcript.UIMessagePart{}, false, nil
	}
	part := parts[index]
	if err := loadProjectedPartResult(ctx, queries, key, int64(index), &part); err != nil {
		return transcript.UIMessagePart{}, false, err
	}
	return part, true, nil
}

// loadProjectedPartResult adds the output and the error text to the header of one part.
func loadProjectedPartResult(
	ctx context.Context, queries *sqlcgen.Queries, key string, index int64, part *transcript.UIMessagePart,
) error {
	stored, err := queries.ListTranscriptEntryPartResult(ctx, sqlcgen.ListTranscriptEntryPartResultParams{
		EntryKey: key, PartIndex: index, OutputField: partOutputField, ErrorField: partErrorField,
	})
	if err != nil {
		return fmt.Errorf("store: read transcript entry %q part %d: %w", key, index, err)
	}
	rows := make([]sqlcgen.ListTranscriptEntryPartsRow, 0, len(stored))
	for _, row := range stored {
		rows = append(rows, sqlcgen.ListTranscriptEntryPartsRow(row))
	}
	if err := hydrateEntryParts(ctx, queries, rows); err != nil {
		return fmt.Errorf("store: restore transcript entry %q part %d: %w", key, index, err)
	}
	for _, row := range rows {
		if err := applyProjectionPartField(part, row); err != nil {
			return fmt.Errorf("%w: decode message %q part %d: %v", transcript.ErrProjectionCorrupt, key, index, err)
		}
	}
	return nil
}
