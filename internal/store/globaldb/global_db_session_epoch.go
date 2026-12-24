package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// SessionTranscriptEpoch returns the durable transcript reset epoch for one session.
func (g *SessionRepo) SessionTranscriptEpoch(ctx context.Context, sessionID string) (int64, error) {
	if err := g.checkReady(ctx, "read session transcript epoch"); err != nil {
		return 0, err
	}
	target := strings.TrimSpace(sessionID)
	if target == "" {
		return 0, errors.New("store: session id is required")
	}

	epoch, err := g.readQueries.GetSessionTranscriptEpoch(ctx, target)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, fmt.Errorf("%w: %s", store.ErrSessionNotFound, target)
		}
		return 0, fmt.Errorf("store: read session transcript epoch %q: %w", target, err)
	}
	return epoch, nil
}

// EnsureSessionTranscriptEpoch raises one session transcript epoch to update.Minimum without incrementing past it.
func (g *SessionRepo) EnsureSessionTranscriptEpoch(
	ctx context.Context,
	update store.SessionTranscriptEpochUpdate,
) (int64, error) {
	if err := g.checkReady(ctx, "ensure session transcript epoch"); err != nil {
		return 0, err
	}
	if err := update.Validate(); err != nil {
		return 0, err
	}

	var epoch int64
	err := g.withImmediateTransaction(ctx, "ensure session transcript epoch", func(exec globalSQLExecutor) error {
		var err error
		now := g.now()
		params := sqlcgen.EnsureSessionTranscriptEpochParams{
			Minimum:   update.Minimum,
			UpdatedAt: store.FormatTimestamp(now),
			ID:        update.SessionID,
		}
		epoch, err = sqlcgen.New(exec).EnsureSessionTranscriptEpoch(ctx, params)
		if err == nil {
			recordCaseJournalClear(ctx, exec, update.SessionID, epoch, now)
		}
		return err
	})
	if err == nil {
		return epoch, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("store: ensure session transcript epoch %q: %w", update.SessionID, err)
	}

	return g.SessionTranscriptEpoch(ctx, update.SessionID)
}
