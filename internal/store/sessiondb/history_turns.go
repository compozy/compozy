package sessiondb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

func (s *SessionDB) olderHistoryTurns(
	ctx context.Context, before store.EventQuery, ids []string,
) ([]string, error) {
	s.acceptMu.RLock()
	defer s.acceptMu.RUnlock()
	if s.state.Load() != sessionStateOpen {
		return nil, store.ErrClosed
	}
	return queryOlderHistoryTurns(ctx, s.readDB, before, ids)
}

func (s *ReadOnlySessionDB) olderHistoryTurns(
	ctx context.Context, before store.EventQuery, ids []string,
) ([]string, error) {
	return queryOlderHistoryTurns(ctx, s.db, before, ids)
}

// Probe each candidate once through the turn index, without reading older
// payloads. Use exactly the filters of the event window, including archive
// and time bounds, so a filtered-out prefix cannot disqualify a turn.
func queryOlderHistoryTurns(
	ctx context.Context, db *sql.DB, before store.EventQuery, ids []string,
) (incomplete []string, err error) {
	candidates, err := json.Marshal(ids)
	if err != nil {
		return nil, fmt.Errorf("store: encode history turn ids: %w", err)
	}
	where, args := eventQueryFilters(before)
	where = append(where, "turn_id = candidate.value")
	// dynamic-sql: optional predicates match the event window, all values stay bound.
	var query strings.Builder
	query.WriteString("SELECT value FROM json_each(?) AS candidate WHERE EXISTS (")
	query.WriteString(store.AppendWhere("SELECT 1 FROM events INDEXED BY idx_events_turn", where))
	query.WriteByte(')')
	rows, err := db.QueryContext(ctx, query.String(),
		append([]any{string(candidates)}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("store: query earlier turn events: %w", err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("store: close earlier turn rows: %w", closeErr))
		}
	}()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("store: scan earlier turn event: %w", err)
		}
		incomplete = append(incomplete, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate earlier turn rows: %w", err)
	}
	return incomplete, nil
}
