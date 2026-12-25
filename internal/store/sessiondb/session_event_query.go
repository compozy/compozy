package sessiondb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb/sqlcgen"
)

// Query returns events filtered by the supplied options.
func (s *SessionDB) Query(ctx context.Context, query store.EventQuery) ([]store.SessionEvent, error) {
	if s == nil {
		return nil, errors.New("store: session database is required")
	}
	if ctx == nil {
		return nil, errors.New("store: query events context is required")
	}
	s.acceptMu.RLock()
	defer s.acceptMu.RUnlock()
	if s.state.Load() != sessionStateOpen {
		return nil, store.ErrClosed
	}
	return querySessionEvents(ctx, s.readDB, query, s.owner.SessionID, "session event")
}

// querySessionEvents reads rows and their blobs in one snapshot, so a clear between
// the two reads cannot remove a blob that a returned row needs.
func querySessionEvents(
	ctx context.Context, db *sql.DB, query store.EventQuery, sessionID, label string,
) (events []store.SessionEvent, err error) {
	plan, err := buildEventQuerySQL(sessionEventProjection(query), query)
	if err != nil {
		return nil, err
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("store: query %ss: %w", label, err)
	}
	defer func() {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			joinSessionCleanupError(&err, fmt.Errorf("store: close %s read: %w", label, rollbackErr))
		}
	}()
	// dynamic-sql: buildEventQuerySQL composes the selected projection, optional filters, cursors, and limiting.
	rows, err := tx.QueryContext(ctx, plan.statement, plan.args...)
	if err != nil {
		return nil, fmt.Errorf("store: query %ss: %w", label, err)
	}
	var referenced referencedSequences
	events, err = scanSessionEvents(ctx, rows, plan.reverse, sessionID, label, &referenced)
	if err != nil {
		return nil, err
	}
	if err := referenced.hydrate(ctx, sqlcgen.New(tx), events); err != nil {
		return nil, err
	}
	return events, nil
}

// EventWindowSequences finds the sequence bounds for events in [since, until).
func (s *SessionDB) EventWindowSequences(
	ctx context.Context, kind string, since, until time.Time,
) (first, last int64, err error) {
	if s == nil {
		return 0, 0, errors.New("store: session database is required")
	}
	if ctx == nil {
		return 0, 0, errors.New("store: query event window context is required")
	}
	s.acceptMu.RLock()
	defer s.acceptMu.RUnlock()
	if s.state.Load() != sessionStateOpen {
		return 0, 0, store.ErrClosed
	}
	return eventWindowSequences(ctx, s.readDB, kind, since, until)
}

func eventWindowSequences(
	ctx context.Context, db *sql.DB, kind string, since, until time.Time,
) (first, last int64, err error) {
	bounds, err := sqlcgen.New(db).EventWindowSequences(ctx, sqlcgen.EventWindowSequencesParams{
		EventType: kind, Since: store.FormatTimestamp(since), Until: store.FormatTimestamp(until),
	})
	if err != nil {
		return 0, 0, fmt.Errorf("store: locate event window sequences: %w", err)
	}
	return bounds.FirstSequence, bounds.LastSequence, nil
}

// History returns ordered session events grouped by turn id.
func (s *SessionDB) History(ctx context.Context, query store.EventQuery) ([]store.TurnHistory, error) {
	return queryTurnHistory(ctx, query, s.Query, s.olderHistoryTurns)
}

func currentMaxSequence(ctx context.Context, db *sql.DB) (int64, error) {
	return sqlcgen.New(db).MaxEventSequence(ctx)
}
