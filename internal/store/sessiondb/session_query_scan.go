package sessiondb

import (
	"database/sql"
	"errors"
	"fmt"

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
	rows *sql.Rows, sessionID, label string,
) (events []store.SessionEvent, err error) {
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			joinSessionCleanupError(&err, fmt.Errorf("store: close %s rows: %w", label, closeErr))
		}
	}()
	event := store.SessionEvent{SessionID: sessionID}
	var timestamp string
	events = make([]store.SessionEvent, 0)
	for rows.Next() {
		if err := rows.Scan(&event.ID, &event.Sequence, &event.TurnID, &event.Type,
			&event.AgentName, &event.Content, &event.Archived, &timestamp); err != nil {
			return nil, fmt.Errorf("store: scan %s: %w", label, err)
		}
		event.Timestamp, err = store.ParseTimestamp(timestamp)
		if err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate %ss: %w", label, err)
	}
	return events, nil
}
