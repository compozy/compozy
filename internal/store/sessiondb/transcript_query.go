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
	tx, cleanup, err := beginTranscriptRead(ctx, db, query.History)
	if err != nil {
		return transcript.Page{}, fmt.Errorf("store: begin transcript page read: %w", err)
	}
	defer cleanup(&err)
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

	read := transcriptRead{query.History, page.Generation, query.Details}
	var entries []transcript.Entry
	if query.ConversationTail {
		entries, page.MessageCount, err = read.conversationTail(ctx, sqlcgen.New(tx), query.Limit+1)
	} else {
		entries, err = read.page(ctx, tx, query)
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

type transcriptRead struct {
	history    transcript.HistoryReader
	generation int64
	details    transcript.DetailMode
}

func (read transcriptRead) page(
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
			entry, mapErr := read.entry(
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
		entry, mapErr := read.entryBefore(ctx, queries, row, query.PartHeaders)
		if mapErr != nil {
			return nil, mapErr
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

func (read transcriptRead) entryBefore(
	ctx context.Context, queries *sqlcgen.Queries, row sqlcgen.ListTranscriptEntriesBeforeRow, partHeaders bool,
) (transcript.Entry, error) {
	stored := projectedMessage{row.EntryKey, row.MessageJson, row.PartCount, row.Complete != 0}
	if partHeaders {
		// Decode only the message itself. The part headers follow.
		stored.parts = 0
		read.history = nil
	}
	entry, err := read.entry(
		ctx, queries, stored, row.StartSequence, row.UpdatedSequence, row.EventType, row.MarkerJson,
	)
	if err != nil || !partHeaders || row.PartCount == 0 {
		return entry, err
	}
	entry.Message.Parts, err = projectedPartHeaders(ctx, queries, row.EntryKey, row.PartCount)
	return entry, err
}

// projectedPartHeaders decodes the parts of one entry without their payload rows. It proves that each
// stored part has one valid header, as a complete read does.
func projectedPartHeaders(
	ctx context.Context, queries *sqlcgen.Queries, key string, count int64,
) ([]transcript.UIMessagePart, error) {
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
	parts := make([]transcript.UIMessagePart, len(rows))
	for index, row := range rows {
		if row.PartIndex != int64(index) || row.Header == "" {
			return nil, fmt.Errorf(
				"%w: message %q has no single header for part %d", transcript.ErrProjectionCorrupt, key, index,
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

func (read transcriptRead) conversationTail(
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
		entry, err := read.entry(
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
	tx, cleanup, err := beginTranscriptRead(ctx, db, query.History)
	if err != nil {
		return transcript.ChangePage{}, fmt.Errorf("store: begin transcript changes read: %w", err)
	}
	defer cleanup(&err)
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
	if base := query.PatchBase; base != nil &&
		(base.Generation != page.Generation || base.Sequence > query.AfterSequence) {
		query.PatchBase = nil
	}
	read := transcriptRead{query.History, page.Generation, query.Details}
	entries, hasMore, err := read.changes(ctx, sqlcgen.New(tx), rows, query)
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

func beginTranscriptRead(
	ctx context.Context,
	db *sql.DB,
	history transcript.HistoryReader,
) (*sql.Tx, func(*error), error) {
	opts := &sql.TxOptions{ReadOnly: true}
	var tx *sql.Tx
	var conn *sql.Conn
	var err error
	if history == nil {
		tx, err = db.BeginTx(ctx, opts)
	} else {
		// Keep pool admission cancellable, but let a shared decode finish in its original snapshot.
		conn, err = db.Conn(ctx)
		if err != nil {
			return nil, nil, err
		}
		tx, err = conn.BeginTx(context.WithoutCancel(ctx), opts)
		if err != nil {
			return nil, nil, errors.Join(err, conn.Close())
		}
	}
	if err != nil {
		return nil, nil, err
	}
	return tx, func(result *error) {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			joinSessionCleanupError(result, fmt.Errorf("store: close transcript read: %w", rollbackErr))
		}
		if conn != nil {
			if closeErr := conn.Close(); closeErr != nil {
				joinSessionCleanupError(result, fmt.Errorf("store: release transcript connection: %w", closeErr))
			}
		}
	}, nil
}

func commitTranscriptRead(ctx context.Context, tx *sql.Tx) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	err := tx.Commit()
	if errors.Is(err, sql.ErrTxDone) && ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func (read transcriptRead) changes(
	ctx context.Context,
	queries *sqlcgen.Queries,
	rows []sqlcgen.ListTranscriptChangesRow,
	query transcript.ChangeQuery,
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
		if groups > query.Limit {
			hasMore = true
			break
		}
		entry, err := read.readChangedTranscriptEntry(ctx, queries, row, query.PatchBase)
		if err != nil {
			return nil, false, err
		}
		entries = append(entries, entry)
	}
	return entries, hasMore, nil
}

func materializedTranscriptEntry(
	ctx context.Context, queries *sqlcgen.Queries, stored projectedMessage, startSequence, updatedSequence int64,
	eventType string, markerJSON sql.NullString,
) (transcript.Entry, error) {
	return transcriptRead{}.entry(ctx, queries, stored, startSequence, updatedSequence, eventType, markerJSON)
}

func (read transcriptRead) entry(
	ctx context.Context,
	queries *sqlcgen.Queries,
	stored projectedMessage,
	startSequence int64,
	updatedSequence int64,
	eventType string,
	markerJSON sql.NullString,
) (transcript.Entry, error) {
	load := func(ctx context.Context) (transcript.Entry, error) {
		message, err := stored.decodeWithDetails(ctx, queries, read.details, startSequence)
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
	if !stored.complete || read.history == nil {
		return load(ctx)
	}
	return read.history.ReadEntry(ctx, read.generation, stored.key, updatedSequence, read.details, load)
}
