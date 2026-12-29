package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// DeleteSession removes one durable session catalog row and tombstones any derive
// receipt whose child it was, in the same transaction.
func (g *SessionRepo) DeleteSession(ctx context.Context, sessionID string) error {
	return g.deleteSession(ctx, sessionID, "", "")
}

func (g *SessionRepo) DeleteSessionWithSubagent(ctx context.Context, sessionID, workspace, subagentID string) error {
	return g.deleteSession(ctx, sessionID, workspace, subagentID)
}

func (g *SessionRepo) deleteSession(ctx context.Context, sessionID, workspace, subagentID string) error {
	if err := g.checkReady(ctx, "delete session"); err != nil {
		return err
	}
	target := strings.TrimSpace(sessionID)
	if target == "" {
		return fmt.Errorf("store: session id is required")
	}
	deletedAt := g.now()
	if err := g.withImmediateTransaction(
		ctx,
		"repair cases before session deletion",
		func(exec globalSQLExecutor) error {
			return repairSessionCaseFacts(ctx, exec, target, deletedAt)
		},
	); err != nil {
		slog.WarnContext(ctx, "case repair before deletion failed", "session_id", target, "error", err)
	}
	return g.withSessionDeleteTransaction(ctx, "delete session", []string{target}, func(exec globalSQLExecutor) error {
		queries := sqlcgen.New(exec)
		if err := guardSessionReplacement(ctx, queries, target, true); err != nil {
			return err
		}
		main, err := queries.IsInstanceMainSession(ctx, sql.NullString{String: target, Valid: true})
		if err != nil {
			return err
		}
		if main {
			return store.ErrSessionIsInstanceMain
		}
		childID := sql.NullString{String: target, Valid: true}
		recordCaseSessionDelete(ctx, exec, target, deletedAt)
		if subagentID != "" {
			if err := deleteLinkedSubagent(ctx, queries, childID, workspace, subagentID); err != nil {
				return err
			}
		} else if err := queries.StopDeletedSubagentChildActivity(ctx, sqlcgen.StopDeletedSubagentChildActivityParams{
			ChildID: childID, Now: store.FormatTimestamp(deletedAt),
		}); err != nil {
			return fmt.Errorf("store: stop deleted subagent child activity %q: %w", target, err)
		}
		affected, err := queries.DeleteSession(ctx, target)
		if err != nil {
			return fmt.Errorf("store: delete session %q: %w", target, err)
		}
		if affected == 0 {
			return fmt.Errorf("store: delete session %q: %w", target, store.ErrSessionNotFound)
		}
		if err := queries.DeleteFinishedToolProcessesBySession(ctx, target); err != nil {
			return fmt.Errorf("store: delete process records of session %q: %w", target, err)
		}
		return markSessionDeleted(ctx, queries, target, deletedAt)
	})
}

// This runs in the session delete transaction so a failed delete leaves the child link available for retry.
func deleteLinkedSubagent(
	ctx context.Context, queries *sqlcgen.Queries, childID sql.NullString, workspace, subagentID string,
) error {
	row, err := queries.GetSubagentByChild(ctx, childID)
	if errors.Is(err, sql.ErrNoRows) {
		return store.ErrSubagentNotFound
	}
	if err != nil {
		return err
	}
	if row.ID != subagentID || row.WorkspaceID != workspace || row.Origin != store.SubagentOriginDelegated {
		return store.ErrSubagentNotFound
	}
	deleted, err := queries.DeleteSubagent(ctx, sqlcgen.DeleteSubagentParams{WorkspaceID: workspace, ID: subagentID})
	if err == nil && deleted == 0 {
		return store.ErrSubagentNotFound
	}
	return err
}
