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
	ctx context.Context, toolCallID string,
) (transcript.UIMessagePart, bool, error) {
	if s == nil || s.db == nil {
		return transcript.UIMessagePart{}, false, errors.New("store: session database is required")
	}
	s.acceptMu.RLock()
	defer s.acceptMu.RUnlock()
	if s.state.Load() != sessionStateOpen {
		return transcript.UIMessagePart{}, false, store.ErrClosed
	}
	return queryTranscriptToolPart(ctx, s.readDB, toolCallID)
}

// TranscriptToolPart reads one tool call without a live writer.
func (s *ReadOnlySessionDB) TranscriptToolPart(
	ctx context.Context, toolCallID string,
) (transcript.UIMessagePart, bool, error) {
	if s == nil || s.db == nil {
		return transcript.UIMessagePart{}, false, errors.New("store: read-only session database is required")
	}
	return queryTranscriptToolPart(ctx, s.db, toolCallID)
}

func (l *readOnlyPoolLease) TranscriptToolPart(
	ctx context.Context, toolCallID string,
) (transcript.UIMessagePart, bool, error) {
	if l == nil || l.entry == nil || l.entry.recorder == nil {
		return transcript.UIMessagePart{}, false, errors.New("store: read-only pool lease recorder is required")
	}
	reader, ok := l.entry.recorder.(transcript.ToolPartReader)
	if !ok {
		return transcript.UIMessagePart{}, false, errors.New("store: pooled recorder has no tool call reads")
	}
	return reader.TranscriptToolPart(ctx, toolCallID)
}

func queryTranscriptToolPart(
	ctx context.Context, db *sql.DB, toolCallID string,
) (part transcript.UIMessagePart, found bool, err error) {
	if ctx == nil {
		return transcript.UIMessagePart{}, false, errors.New("store: transcript tool call context is required")
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return transcript.UIMessagePart{}, false, fmt.Errorf("store: begin transcript tool call read: %w", err)
	}
	defer func() {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			joinSessionCleanupError(&err, fmt.Errorf("store: close transcript tool call read: %w", rollbackErr))
		}
	}()
	if _, err := loadProjectionState(ctx, tx); err != nil {
		return transcript.UIMessagePart{}, false, err
	}
	part, found, err = transcriptToolPart(ctx, sqlcgen.New(tx), toolCallID)
	if err != nil {
		return transcript.UIMessagePart{}, false, err
	}
	if err := commitTranscriptRead(ctx, tx); err != nil {
		return transcript.UIMessagePart{}, false, fmt.Errorf("store: commit transcript tool call read: %w", err)
	}
	return part, found, nil
}

func transcriptToolPart(
	ctx context.Context, queries *sqlcgen.Queries, toolCallID string,
) (transcript.UIMessagePart, bool, error) {
	row, err := queries.GetTranscriptToolEntry(ctx, toolCallID)
	if errors.Is(err, sql.ErrNoRows) {
		return transcript.UIMessagePart{}, false, nil
	}
	if err != nil {
		return transcript.UIMessagePart{}, false, fmt.Errorf("store: find transcript tool call: %w", err)
	}
	if row.PartCount == 0 {
		// An entry of an older release holds its parts in the message.
		message, err := projectedMessage{key: row.EntryKey, raw: row.MessageJson}.decode(ctx, queries)
		if err != nil {
			return transcript.UIMessagePart{}, false, err
		}
		index := transcript.ToolPartIndex(message.Parts, toolCallID)
		if index < 0 {
			return transcript.UIMessagePart{}, false, nil
		}
		return message.Parts[index], true, nil
	}
	parts, err := projectedPartHeaders(ctx, queries, row.EntryKey, row.PartCount)
	if err != nil {
		return transcript.UIMessagePart{}, false, err
	}
	index := transcript.ToolPartIndex(parts, toolCallID)
	if index < 0 {
		return transcript.UIMessagePart{}, false, nil
	}
	part := parts[index]
	if err := loadProjectedPartResult(ctx, queries, row.EntryKey, int64(index), &part); err != nil {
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
