package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// RecentAttentionSessionIDs lists the sessions whose attention or interactions changed at or after since,
// newest first.
func (g *SessionRepo) RecentAttentionSessionIDs(ctx context.Context, since time.Time, limit int) ([]string, error) {
	if err := g.checkReady(ctx, "list recent attention sessions"); err != nil {
		return nil, err
	}
	if limit <= 0 {
		return nil, errors.New("store: recent attention limit must be positive")
	}
	ids, err := sqlcgen.New(g.readDB).ListRecentAttentionSessionIDs(ctx, sqlcgen.ListRecentAttentionSessionIDsParams{
		Since: sql.NullString{String: store.FormatTimestamp(since), Valid: true}, RowLimit: int64(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("store: list recent attention sessions: %w", err)
	}
	return ids, nil
}

// ListSessionInteractionsSince returns the unanswered interactions of a session and those that ended at or
// after since. A restart orphans a request but it still waits for an answer. Older history stays unread.
func (g *SessionRepo) ListSessionInteractionsSince(
	ctx context.Context, sessionID string, since time.Time,
) ([]store.PendingInteraction, error) {
	if err := g.checkReady(ctx, "list recent interactions"); err != nil {
		return nil, err
	}
	target := strings.TrimSpace(sessionID)
	if target == "" {
		return nil, errors.New("store: session id is required")
	}
	rows, err := sqlcgen.New(g.readDB).ListSessionInteractionsSince(ctx, sqlcgen.ListSessionInteractionsSinceParams{
		SessionID: target, Since: sql.NullString{String: store.FormatTimestamp(since), Valid: true},
	})
	if err != nil {
		return nil, fmt.Errorf("store: list recent interactions: %w", err)
	}
	interactions := make([]store.PendingInteraction, 0, len(rows))
	for _, row := range rows {
		interaction, err := (pendingInteractionRow{
			interactionID: row.InteractionID, sessionID: row.SessionID, kind: row.Kind,
			providerRequestID: row.ProviderRequestID, turnID: row.TurnID, title: row.Title,
			payloadJSON: row.PayloadJson, status: row.Status, createdAt: row.CreatedAt, resolvedAt: row.ResolvedAt,
			resolution: row.Resolution, resolvedBy: row.ResolvedBy, expiresAt: row.ExpiresAt,
		}).interaction()
		if err != nil {
			return nil, err
		}
		interactions = append(interactions, interaction)
	}
	return interactions, nil
}
