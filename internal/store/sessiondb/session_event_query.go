package sessiondb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb/sqlcgen"
)

const sessionEventsOrderASCClause = " ORDER BY sequence ASC"

// Query returns events filtered by the supplied options.
func (s *SessionDB) Query(ctx context.Context, query store.EventQuery) ([]store.SessionEvent, error) {
	if s == nil {
		return nil, errors.New("store: session database is required")
	}
	if ctx == nil {
		return nil, errors.New("store: query events context is required")
	}
	sqlQuery, args, err := buildEventQuerySQL(sessionEventProjection(query), query)
	if err != nil {
		return nil, err
	}
	s.acceptMu.RLock()
	defer s.acceptMu.RUnlock()
	if s.state.Load() != sessionStateOpen {
		return nil, store.ErrClosed
	}

	// dynamic-sql: buildEventQuerySQL composes optional filters, cursor bounds, and recent-window limiting.
	rows, err := s.readDB.QueryContext(ctx, sqlQuery, args...)
	if err != nil {
		return nil, fmt.Errorf("store: query session events: %w", err)
	}
	return scanSessionEvents(rows, s.owner.SessionID, "session event")
}

// History returns ordered session events grouped by turn id.
func (s *SessionDB) History(ctx context.Context, query store.EventQuery) ([]store.TurnHistory, error) {
	return queryTurnHistory(ctx, query, s.Query, s.olderHistoryTurns)
}

func currentMaxSequence(ctx context.Context, db *sql.DB) (int64, error) {
	return sqlcgen.New(db).MaxEventSequence(ctx)
}

func nextEventSequence(ctx context.Context, tx projectionDB) (int64, error) {
	current, err := sqlcgen.New(tx).MaxEventSequence(ctx)
	if err != nil {
		return 0, fmt.Errorf("store: query next session event sequence: %w", err)
	}
	return current + 1, nil
}
