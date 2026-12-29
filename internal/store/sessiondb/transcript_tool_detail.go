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
	_ transcript.ToolDetailReader = (*SessionDB)(nil)
	_ transcript.ToolDetailReader = (*ReadOnlySessionDB)(nil)
	_ transcript.ToolDetailReader = (*readOnlyPoolLease)(nil)
)

// TranscriptToolDetail returns the exact entry revision that owns the call.
func (s *SessionDB) TranscriptToolDetail(
	ctx context.Context,
	entryID, toolCallID string,
) (transcript.ToolDetail, bool, error) {
	if s == nil || s.db == nil {
		return transcript.ToolDetail{}, false, errors.New("store: session database is required")
	}
	s.acceptMu.RLock()
	defer s.acceptMu.RUnlock()
	if s.state.Load() != sessionStateOpen {
		return transcript.ToolDetail{}, false, store.ErrClosed
	}
	return queryTranscriptToolDetail(ctx, s.readDB, entryID, toolCallID)
}

// TranscriptToolDetail reads one tool call without a live writer.
func (s *ReadOnlySessionDB) TranscriptToolDetail(
	ctx context.Context,
	entryID, toolCallID string,
) (transcript.ToolDetail, bool, error) {
	if s == nil || s.db == nil {
		return transcript.ToolDetail{}, false, errors.New("store: read-only session database is required")
	}
	return queryTranscriptToolDetail(ctx, s.db, entryID, toolCallID)
}

func (l *readOnlyPoolLease) TranscriptToolDetail(
	ctx context.Context,
	entryID, toolCallID string,
) (transcript.ToolDetail, bool, error) {
	if l == nil || l.entry == nil || l.entry.recorder == nil {
		return transcript.ToolDetail{}, false, errors.New("store: read-only pool lease recorder is required")
	}
	reader, ok := l.entry.recorder.(transcript.ToolDetailReader)
	if !ok {
		return transcript.ToolDetail{}, false, errors.New("store: pooled recorder has no tool detail reads")
	}
	return reader.TranscriptToolDetail(ctx, entryID, toolCallID)
}

func queryTranscriptToolDetail(
	ctx context.Context,
	db *sql.DB,
	entryID, toolCallID string,
) (transcript.ToolDetail, bool, error) {
	return queryProjectedTool(ctx, db, func(tx *sql.Tx, generation int64) (transcript.ToolDetail, bool, error) {
		queries := sqlcgen.New(tx)
		row, err := queries.GetTranscriptDetailEntry(ctx, entryID)
		if errors.Is(err, sql.ErrNoRows) {
			return transcript.ToolDetail{}, false, nil
		}
		if err != nil {
			return transcript.ToolDetail{}, false, fmt.Errorf("store: read transcript tool entry: %w", err)
		}
		stored := projectedMessage{key: row.EntryKey, raw: row.MessageJson, parts: row.PartCount}
		part, found, err := stored.toolDetail(ctx, queries, toolCallID)
		if err != nil || !found {
			return transcript.ToolDetail{}, false, err
		}
		return transcript.ToolDetail{
			EntryID: entryID, Generation: generation, UpdatedSequence: row.UpdatedSequence, Part: part,
		}, true, nil
	})
}

func (m projectedMessage) toolDetail(
	ctx context.Context,
	queries *sqlcgen.Queries,
	toolCallID string,
) (transcript.UIMessagePart, bool, error) {
	var parts []transcript.UIMessagePart
	if m.parts == 0 {
		message, err := m.decode(ctx, queries)
		if err != nil {
			return transcript.UIMessagePart{}, false, err
		}
		parts = message.Parts
	} else {
		headers, err := projectedPartHeaders(ctx, queries, m.key, m.parts)
		if err != nil {
			return transcript.UIMessagePart{}, false, err
		}
		parts = headers
	}
	index := transcript.ToolPartIndex(parts, toolCallID)
	if index < 0 {
		return transcript.UIMessagePart{}, false, nil
	}
	if m.parts == 0 {
		return parts[index], true, nil
	}
	stored, err := queries.ListTranscriptDetailFields(ctx, sqlcgen.ListTranscriptDetailFieldsParams{
		EntryKey: m.key, PartIndex: int64(index),
	})
	if err != nil {
		return transcript.UIMessagePart{}, false, fmt.Errorf("store: read transcript tool fields: %w", err)
	}
	rows := make([]sqlcgen.ListTranscriptEntryPartsRow, len(stored))
	for i, row := range stored {
		rows[i] = sqlcgen.ListTranscriptEntryPartsRow(row)
		rows[i].PartIndex = 0
	}
	if err := hydrateEntryParts(ctx, queries, rows); err != nil {
		return transcript.UIMessagePart{}, false, fmt.Errorf("store: restore transcript tool fields: %w", err)
	}
	result, err := assembleProjectionParts(rows, 1, false)
	if err != nil {
		return transcript.UIMessagePart{}, false, fmt.Errorf(
			"%w: decode transcript tool: %v",
			transcript.ErrProjectionCorrupt,
			err,
		)
	}
	return result[0], true, nil
}
