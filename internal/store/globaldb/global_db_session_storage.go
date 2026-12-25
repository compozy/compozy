package globaldb

import (
	"context"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// ListUnconvertedSessions returns the stopped sessions of all profiles whose event database has
// no recorded result for this storage format.
func (g *SessionRepo) ListUnconvertedSessions(ctx context.Context, format int64) ([]string, error) {
	if err := g.checkReady(ctx, "list unconverted sessions"); err != nil {
		return nil, err
	}
	ids, err := g.readQueries.ListUnconvertedSessions(ctx, format)
	if err != nil {
		return nil, fmt.Errorf("store: list unconverted sessions: %w", err)
	}
	return ids, nil
}

// RecordSessionStorageConversion stores the final result of one session for a storage format.
func (g *SessionRepo) RecordSessionStorageConversion(
	ctx context.Context, sessionID string, format int64, outcome store.SessionStorageOutcome,
) error {
	if err := g.checkReady(ctx, "record session storage conversion"); err != nil {
		return err
	}
	return g.withImmediateTransaction(ctx, "record session storage conversion", func(exec globalSQLExecutor) error {
		if err := sqlcgen.New(exec).RecordSessionStorageConversion(ctx, sqlcgen.RecordSessionStorageConversionParams{
			SessionID: strings.TrimSpace(sessionID), Format: format, Outcome: string(outcome),
			FinishedAt: store.FormatTimestamp(g.now()),
		}); err != nil {
			return fmt.Errorf("store: record storage conversion of session %q: %w", sessionID, err)
		}
		return nil
	})
}
