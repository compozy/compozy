package globaldb

import (
	"context"
	"fmt"

	"github.com/compozy/compozy/internal/store"
)

// SessionUpdateTimes returns every session of this daemon, with archived sessions, from newest to
// oldest. It does not change a row, because the caller compares the times with an earlier read.
func (g *SessionRepo) SessionUpdateTimes(ctx context.Context) ([]store.SessionUpdateTime, error) {
	if err := g.checkReady(ctx, "list session update times"); err != nil {
		return nil, err
	}
	rows, err := g.readQueries.ListSessionUpdateTimes(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: list session update times: %w", err)
	}
	sessions := make([]store.SessionUpdateTime, len(rows))
	for index, row := range rows {
		updatedAt, err := store.ParseTimestamp(row.UpdatedAt)
		if err != nil {
			return nil, fmt.Errorf("store: parse update time of session %q: %w", row.ID, err)
		}
		sessions[index] = store.SessionUpdateTime{ID: row.ID, UpdatedAt: updatedAt}
	}
	return sessions, nil
}

// SessionExists reports whether the catalog has the session, in any state.
func (g *SessionRepo) SessionExists(ctx context.Context, sessionID string) (bool, error) {
	if err := g.checkReady(ctx, "check session"); err != nil {
		return false, err
	}
	found, err := g.readQueries.SessionExists(ctx, sessionID)
	if err != nil {
		return false, fmt.Errorf("store: check session %q: %w", sessionID, err)
	}
	return found, nil
}

// CountSessions returns the number of sessions of this daemon, with archived sessions.
func (g *SessionRepo) CountSessions(ctx context.Context) (int64, error) {
	if err := g.checkReady(ctx, "count sessions"); err != nil {
		return 0, err
	}
	count, err := g.readQueries.CountSessions(ctx)
	if err != nil {
		return 0, fmt.Errorf("store: count sessions: %w", err)
	}
	return count, nil
}
