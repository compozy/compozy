package sessiondb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb/sqlcgen"
	"github.com/compozy/compozy/internal/transcript"
)

var (
	_ transcript.Reader       = (*SessionDB)(nil)
	_ transcript.Reader       = (*ReadOnlySessionDB)(nil)
	_ transcript.RangeCounter = (*SessionDB)(nil)
	_ transcript.RangeCounter = (*ReadOnlySessionDB)(nil)
)

// TranscriptPage returns one bounded materialized transcript window.
func (s *SessionDB) TranscriptPage(
	ctx context.Context,
	query transcript.PageQuery,
) (transcript.Page, error) {
	if s == nil || s.db == nil {
		return transcript.Page{}, errors.New("store: session database is required")
	}
	if ctx == nil {
		return transcript.Page{}, errors.New("store: transcript page context is required")
	}
	s.acceptMu.RLock()
	defer s.acceptMu.RUnlock()
	if s.state.Load() != sessionStateOpen {
		return transcript.Page{}, store.ErrClosed
	}
	return queryTranscriptPage(ctx, s.readDB, query)
}

// TranscriptChanges returns entries changed by events after the supplied cursor.
func (s *SessionDB) TranscriptChanges(
	ctx context.Context,
	query transcript.ChangeQuery,
) (transcript.ChangePage, error) {
	if s == nil || s.db == nil {
		return transcript.ChangePage{}, errors.New("store: session database is required")
	}
	if ctx == nil {
		return transcript.ChangePage{}, errors.New("store: transcript changes context is required")
	}
	s.acceptMu.RLock()
	defer s.acceptMu.RUnlock()
	if s.state.Load() != sessionStateOpen {
		return transcript.ChangePage{}, store.ErrClosed
	}
	return queryTranscriptChanges(ctx, s.readDB, query)
}

// TranscriptPage returns one bounded materialized transcript window.
func (s *ReadOnlySessionDB) TranscriptPage(
	ctx context.Context,
	query transcript.PageQuery,
) (transcript.Page, error) {
	if s == nil || s.db == nil {
		return transcript.Page{}, errors.New("store: read-only session database is required")
	}
	if ctx == nil {
		return transcript.Page{}, errors.New("store: read-only transcript page context is required")
	}
	return queryTranscriptPage(ctx, s.db, query)
}

// TranscriptChanges returns entries changed by events after the supplied cursor.
func (s *ReadOnlySessionDB) TranscriptChanges(
	ctx context.Context,
	query transcript.ChangeQuery,
) (transcript.ChangePage, error) {
	if s == nil || s.db == nil {
		return transcript.ChangePage{}, errors.New("store: read-only session database is required")
	}
	if ctx == nil {
		return transcript.ChangePage{}, errors.New("store: read-only transcript changes context is required")
	}
	return queryTranscriptChanges(ctx, s.db, query)
}

func queryTranscriptPage(
	ctx context.Context,
	db *sql.DB,
	query transcript.PageQuery,
) (page transcript.Page, err error) {
	query, err = query.Normalize()
	if err != nil {
		return transcript.Page{}, err
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return transcript.Page{}, fmt.Errorf("store: begin transcript page read: %w", err)
	}
	defer func() {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			joinSessionCleanupError(&err, fmt.Errorf("store: close transcript page read: %w", rollbackErr))
		}
	}()
	state, err := loadProjectionState(ctx, tx)
	if err != nil {
		return transcript.Page{}, err
	}
	page.Generation = state.Generation
	page.MaxSequence, err = sqlcgen.New(tx).MaxActiveEventSequence(ctx)
	if err != nil {
		return transcript.Page{}, fmt.Errorf("store: query transcript max sequence: %w", err)
	}
	if query.ThroughSequence != nil {
		page.MaxSequence = min(page.MaxSequence, *query.ThroughSequence)
	}

	var entries []transcript.Entry
	if query.ConversationTail {
		entries, page.MessageCount, err = queryTranscriptConversationTail(ctx, sqlcgen.New(tx), query.Limit+1)
	} else {
		entries, err = queryMaterializedTranscriptPage(ctx, tx, query)
	}
	if err != nil {
		return transcript.Page{}, fmt.Errorf("store: query transcript page: %w", err)
	}
	if len(entries) > query.Limit {
		page.HasOlder = true
		entries = entries[:query.Limit]
	}
	slices.Reverse(entries)
	page.Entries = entries
	if page.HasOlder && len(entries) > 0 {
		page.NextBeforeSequence = entries[0].StartSequence
	}
	if err := commitTranscriptRead(ctx, tx); err != nil {
		return transcript.Page{}, fmt.Errorf("store: commit transcript page read: %w", err)
	}
	return page, nil
}

func queryMaterializedTranscriptPage(
	ctx context.Context,
	tx *sql.Tx,
	query transcript.PageQuery,
) ([]transcript.Entry, error) {
	if query.MetadataOnly {
		return []transcript.Entry{}, nil
	}
	queries := sqlcgen.New(tx)
	if query.ThroughSequence != nil {
		return queryInheritedTranscriptEntries(ctx, queries, query)
	}
	if query.BeforeSequence == 0 {
		rows, err := queries.ListLatestTranscriptEntries(ctx, int64(query.Limit+1))
		if err != nil {
			return nil, err
		}
		entries := make([]transcript.Entry, 0, len(rows))
		for _, row := range rows {
			entry, mapErr := materializedTranscriptEntry(
				ctx, queries,
				projectedMessage{row.EntryKey, row.MessageJson, row.PartCount, row.Complete != 0},
				row.StartSequence,
				row.UpdatedSequence,
				row.EventType,
				row.MarkerJson,
			)
			if mapErr != nil {
				return nil, mapErr
			}
			entries = append(entries, entry)
		}
		return entries, nil
	}
	rows, err := queries.ListTranscriptEntriesBefore(ctx, sqlcgen.ListTranscriptEntriesBeforeParams{
		BeforeSequence: query.BeforeSequence,
		RowLimit:       int64(query.Limit + 1),
	})
	if err != nil {
		return nil, err
	}
	entries := make([]transcript.Entry, 0, len(rows))
	for _, row := range rows {
		entry, mapErr := transcriptEntryBefore(ctx, queries, row, query.PartHeaders)
		if mapErr != nil {
			return nil, mapErr
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

func transcriptEntryBefore(
	ctx context.Context, queries *sqlcgen.Queries, row sqlcgen.ListTranscriptEntriesBeforeRow, partHeaders bool,
) (transcript.Entry, error) {
	stored := projectedMessage{row.EntryKey, row.MessageJson, row.PartCount, row.Complete != 0}
	if partHeaders {
		// Decode only the message itself. The part headers follow.
		stored.parts = 0
	}
	entry, err := materializedTranscriptEntry(
		ctx, queries, stored, row.StartSequence, row.UpdatedSequence, row.EventType, row.MarkerJson,
	)
	if err != nil || !partHeaders || row.PartCount == 0 {
		return entry, err
	}
	entry.Message.Parts, err = projectedPartHeaders[transcript.UIMessagePart](ctx, queries, row.EntryKey, row.PartCount)
	return entry, err
}

// projectedPartHeaders decodes the parts of one entry without their payload rows. It proves that each
// stored part has a header. T selects the header fields that the caller needs.
func projectedPartHeaders[T transcript.UIMessagePart | replyPartHeader](
	ctx context.Context, queries *sqlcgen.Queries, key string, count int64,
) ([]T, error) {
	rows, err := queries.ListTranscriptEntryPartHeaders(ctx, sqlcgen.ListTranscriptEntryPartHeadersParams{
		EntryKey: key, HeaderField: partHeaderField,
	})
	if err != nil {
		return nil, fmt.Errorf("store: read transcript entry %q part headers: %w", key, err)
	}
	if int64(len(rows)) != count {
		return nil, fmt.Errorf(
			"%w: message %q has %d parts, expected %d", transcript.ErrProjectionCorrupt, key, len(rows), count,
		)
	}
	parts := make([]T, len(rows))
	for index, row := range rows {
		if row.PartIndex != int64(index) || row.Header == "" {
			return nil, fmt.Errorf(
				"%w: message %q has no header for part %d", transcript.ErrProjectionCorrupt, key, index,
			)
		}
		if err := json.Unmarshal([]byte(row.Header), &parts[index]); err != nil {
			return nil, fmt.Errorf(
				"%w: decode message %q part %d: %v", transcript.ErrProjectionCorrupt, key, index, err,
			)
		}
	}
	return parts, nil
}

// Match strings.TrimSpace when deciding whether a text part contains conversation.
const transcriptWhitespace = "\t\n\v\f\r \u0085\u00a0\u1680\u2000\u2001\u2002\u2003\u2004\u2005" +
	"\u2006\u2007\u2008\u2009\u200a\u2028\u2029\u202f\u205f\u3000"

func queryTranscriptConversationTail(
	ctx context.Context, queries *sqlcgen.Queries, limit int,
) ([]transcript.Entry, int, error) {
	params := sqlcgen.ListLatestTranscriptConversationEntriesParams{
		Whitespace:  transcriptWhitespace,
		HeaderField: partHeaderField,
		TextField:   partTextField,
		RowLimit:    int64(limit),
	}
	rows, err := queries.ListLatestTranscriptConversationEntries(ctx, params)
	if err != nil {
		return nil, 0, err
	}
	entries := make([]transcript.Entry, 0, len(rows))
	var count int
	for _, row := range rows {
		entry, err := materializedTranscriptEntry(
			ctx, queries,
			projectedMessage{row.EntryKey, row.MessageJson, row.PartCount, row.Complete != 0},
			row.StartSequence, row.UpdatedSequence, row.EventType, row.MarkerJson,
		)
		if err != nil {
			return nil, 0, err
		}
		count = int(row.MessageCount)
		entries = append(entries, entry)
	}
	return entries, count, nil
}

func queryTranscriptChanges(
	ctx context.Context,
	db *sql.DB,
	query transcript.ChangeQuery,
) (page transcript.ChangePage, err error) {
	query, err = query.Normalize()
	if err != nil {
		return transcript.ChangePage{}, err
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return transcript.ChangePage{}, fmt.Errorf("store: begin transcript changes read: %w", err)
	}
	defer func() {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			joinSessionCleanupError(&err, fmt.Errorf("store: close transcript changes read: %w", rollbackErr))
		}
	}()
	state, err := loadProjectionState(ctx, tx)
	if err != nil {
		return transcript.ChangePage{}, err
	}
	page.Generation = state.Generation
	page.MaxSequence, err = sqlcgen.New(tx).MaxActiveEventSequence(ctx)
	if err != nil {
		return transcript.ChangePage{}, fmt.Errorf("store: query transcript changes max sequence: %w", err)
	}
	page.MinSequence, err = sqlcgen.New(tx).MinActiveEventSequence(ctx)
	if err != nil {
		return transcript.ChangePage{}, fmt.Errorf("store: query retained transcript boundary: %w", err)
	}
	rows, err := sqlcgen.New(tx).ListTranscriptChanges(ctx, sqlcgen.ListTranscriptChangesParams{
		AfterSequence: query.AfterSequence,
		SequenceLimit: int64(query.Limit + 1),
	})
	if err != nil {
		return transcript.ChangePage{}, fmt.Errorf("store: query transcript changes: %w", err)
	}
	entries, hasMore, err := materializedChangeEntries(ctx, sqlcgen.New(tx), rows, query.Limit)
	if err != nil {
		return transcript.ChangePage{}, err
	}
	page.HasMore = hasMore
	page.Entries = entries
	if len(entries) > 0 {
		page.NextAfter = entries[len(entries)-1].Sequence
	} else {
		page.NextAfter = query.AfterSequence
	}
	if err := commitTranscriptRead(ctx, tx); err != nil {
		return transcript.ChangePage{}, fmt.Errorf("store: commit transcript changes read: %w", err)
	}
	return page, nil
}

func commitTranscriptRead(ctx context.Context, tx *sql.Tx) error {
	err := tx.Commit()
	if errors.Is(err, sql.ErrTxDone) && ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func materializedChangeEntries(
	ctx context.Context,
	queries *sqlcgen.Queries,
	rows []sqlcgen.ListTranscriptChangesRow,
	limit int,
) ([]transcript.Entry, bool, error) {
	entries := make([]transcript.Entry, 0, len(rows))
	var previousSequence int64
	groups := 0
	hasMore := false
	for index, row := range rows {
		if index == 0 || row.UpdatedSequence != previousSequence {
			groups++
			previousSequence = row.UpdatedSequence
		}
		entry, err := materializedTranscriptEntry(
			ctx, queries, projectedMessage{row.EntryKey, row.MessageJson, row.PartCount, row.Complete != 0},
			row.StartSequence, row.UpdatedSequence, row.EventType, row.MarkerJson,
		)
		if err != nil {
			return nil, false, err
		}
		if groups > limit {
			hasMore = true
			continue
		}
		entries = append(entries, entry)
	}
	return entries, hasMore, nil
}

func materializedTranscriptEntry(
	ctx context.Context,
	queries *sqlcgen.Queries,
	stored projectedMessage,
	startSequence int64,
	updatedSequence int64,
	eventType string,
	markerJSON sql.NullString,
) (transcript.Entry, error) {
	message, err := stored.decode(ctx, queries)
	if err != nil {
		return transcript.Entry{}, err
	}
	entry := transcript.Entry{
		Message:       message,
		StartSequence: startSequence,
		Sequence:      updatedSequence,
		EventType:     eventType,
	}
	if markerJSON.Valid {
		var marker transcript.Marker
		if err := json.Unmarshal([]byte(markerJSON.String), &marker); err != nil {
			return transcript.Entry{}, fmt.Errorf(
				"%w: decode marker at sequence %d: %v", transcript.ErrProjectionCorrupt, startSequence, err,
			)
		}
		entry.Marker = &marker
	}
	return entry, nil
}
