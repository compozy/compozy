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

// UpdateSessionLineages rewrites the hierarchy columns of every listed session in
// one transaction. A missing session aborts the whole batch.
func (g *SessionRepo) UpdateSessionLineages(
	ctx context.Context,
	workspaceID string,
	updates []store.SessionLineageUpdate,
) error {
	if err := g.checkReady(ctx, "update session lineages"); err != nil {
		return err
	}
	workspaceID = strings.TrimSpace(workspaceID)
	if len(updates) == 0 {
		return nil
	}
	params := make([]sqlcgen.UpdateSessionLineageHierarchyParams, 0, len(updates))
	for i := range updates {
		update := &updates[i]
		sessionID := strings.TrimSpace(update.SessionID)
		if sessionID == "" {
			return errors.New("store: session lineage update session id is required")
		}
		lineage := store.NormalizeSessionLineage(sessionID, &update.Lineage)
		if err := store.ValidateSessionLineage(sessionID, lineage); err != nil {
			return fmt.Errorf("store: validate lineage update for %q: %w", sessionID, err)
		}
		updatedAt := update.UpdatedAt
		if updatedAt.IsZero() {
			updatedAt = g.now()
		}
		params = append(params, sqlcgen.UpdateSessionLineageHierarchyParams{
			ParentSessionID:  nullableSessionString(lineage.ParentSessionID),
			RootSessionID:    nullableSessionString(lineage.RootSessionID),
			SpawnDepth:       int64(lineage.SpawnDepth),
			LineageKind:      string(lineage.Kind),
			AutoStopOnParent: lineage.AutoStopOnParent,
			UpdatedAt:        store.FormatTimestamp(updatedAt),
			WorkspaceID:      workspaceID,
			ID:               sessionID,
		})
	}
	return g.withImmediateTransaction(ctx, "update session lineages", func(exec globalSQLExecutor) error {
		q := sqlcgen.New(exec)
		for i := range params {
			if err := guardLineageSession(ctx, q, workspaceID, params[i].ID); err != nil {
				return err
			}
			if parent := params[i].ParentSessionID; parent.Valid {
				if err := guardLineageSession(ctx, q, workspaceID, parent.String); err != nil {
					return err
				}
			}
		}
		before, err := labelLineageRoots(ctx, exec, workspaceID, params)
		if err != nil {
			return err
		}
		for i := range params {
			affected, err := q.UpdateSessionLineageHierarchy(ctx, params[i])
			if err != nil {
				return fmt.Errorf("update lineage for %q: %w", params[i].ID, err)
			}
			if affected == 0 {
				return fmt.Errorf("%w: %s", store.ErrSessionNotFound, params[i].ID)
			}
		}
		return reconcileLabelLineage(ctx, exec, workspaceID, params, before)
	})
}

func guardLineageSession(ctx context.Context, q *sqlcgen.Queries, workspaceID, id string) error {
	owner, err := q.GetSessionWorkspaceID(ctx, id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && owner != workspaceID) {
		return fmt.Errorf("%w: %s", store.ErrSessionNotFound, id)
	}
	if err != nil {
		return fmt.Errorf("store: read lineage owner for %q: %w", id, err)
	}
	return guardSessionReplacement(ctx, q, id, false)
}

var _ store.SessionLineageStore = (*SessionRepo)(nil)
