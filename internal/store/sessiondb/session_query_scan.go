package sessiondb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/store"
)

func (s *SessionDB) scanHookRunRecords(
	rows *sql.Rows,
) (records []hookspkg.HookRunRecord, err error) {
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("store: close hook run rows: %w", closeErr))
		}
	}()
	records = make([]hookspkg.HookRunRecord, 0)
	for rows.Next() {
		record, scanErr := s.scanHookRunRecord(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		records = append(records, record)
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		return nil, fmt.Errorf("store: iterate hook runs: %w", rowsErr)
	}
	return records, nil
}

// Reuse destinations for a single result set. Scanning into strings and
// appending the event by value keeps every payload independent of Next.
func scanSessionEvents(
	ctx context.Context,
	rows *sql.Rows, reverse bool, sessionID, label string, referenced *referencedSequences,
) (events []store.SessionEvent, err error) {
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			joinSessionCleanupError(&err, fmt.Errorf("store: close %s rows: %w", label, closeErr))
		}
	}()
	event := store.SessionEvent{SessionID: sessionID}
	var timestamp string
	var encoding int64
	return scanEventPage(ctx, rows, reverse, label+"s", &event, func() error {
		if err := rows.Scan(&event.ID, &event.Sequence, &event.TurnID, &event.Type,
			&event.AgentName, &event.Content, &event.Archived, &timestamp, &encoding); err != nil {
			return fmt.Errorf("store: scan %s: %w", label, err)
		}
		if err := referenced.add(event.Sequence, encoding); err != nil {
			return err
		}
		parsed, err := store.ParseTimestamp(timestamp)
		event.Timestamp = parsed
		return err
	})
}

func scanEventPage[T any](
	ctx context.Context,
	rows *sql.Rows, reverse bool, label string, event *T, scan func() error,
) ([]T, error) {
	// QueryContext keeps cancellation bound to rows.Next and rows.Err during iteration.
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate %s: %w", label, err)
	}
	events := make([]T, 0)
	var firstErr error
	for rows.Next() {
		if err := scan(); err != nil {
			if !reverse {
				return nil, err
			}
			// Older rows arrive last on a reverse scan and take precedence in public sequence order.
			firstErr = err
			continue
		}
		if firstErr == nil {
			events = append(events, *event)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Join(firstErr, fmt.Errorf("store: iterate %s: %w", label, err))
	}
	if firstErr != nil {
		return nil, firstErr
	}
	if reverse {
		slices.Reverse(events)
	}
	return events, nil
}
