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

func (g *WorktreeRepo) RemoveMissing(ctx context.Context, workspaceID, id string, at time.Time) (bool, error) {
	if err := g.checkReady(ctx, "remove missing worktree"); err != nil {
		return false, err
	}
	count, err := executeWriteQueryResult(
		ctx,
		g.repoBase,
		"globaldb.RemoveMissingWorktree",
		func(ctx context.Context, queries *sqlcgen.Queries) (int64, error) {
			return queries.RemoveMissingWorktree(ctx, sqlcgen.RemoveMissingWorktreeParams{
				WorkspaceID: strings.TrimSpace(workspaceID), WorktreeID: strings.TrimSpace(id),
				UpdatedAt: store.FormatTimestamp(at),
			})
		},
	)
	if err != nil {
		return false, fmt.Errorf("store: remove missing worktree: %w", err)
	}
	return count == 1, nil
}

// HasActiveWorktreeSession reports whether a live session still owns a
// workspace-scoped worktree binding.
func (g *GlobalDB) HasActiveWorktreeSession(
	ctx context.Context,
	workspaceID string,
	worktreeID string,
) (bool, error) {
	if g == nil || g.Worktrees == nil {
		return false, fmt.Errorf("store: worktree repository is required")
	}
	if err := g.Worktrees.checkReady(ctx, "inspect active worktree sessions"); err != nil {
		return false, err
	}
	var found bool
	err := g.Worktrees.readDB.QueryRowContext(ctx, `
SELECT EXISTS (
  SELECT 1 FROM sessions
  WHERE workspace_id = ? AND worktree_id = ?
    AND state IN ('starting', 'active', 'stopping')
)`, strings.TrimSpace(workspaceID), strings.TrimSpace(worktreeID)).Scan(&found)
	if err != nil {
		return false, fmt.Errorf("store: inspect active worktree sessions: %w", err)
	}
	return found, nil
}

// ActiveSessionWorktrees returns the worktrees that a live session still owns, so a list reads the
// sessions once for all its rows.
func (g *GlobalDB) ActiveSessionWorktrees(ctx context.Context) (map[string]bool, error) {
	if g == nil || g.Worktrees == nil {
		return nil, fmt.Errorf("store: worktree repository is required")
	}
	if err := g.Worktrees.checkReady(ctx, "list active worktree sessions"); err != nil {
		return nil, err
	}
	rows, err := g.Worktrees.readQueries.ListActiveSessionWorktrees(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: list active worktree sessions: %w", err)
	}
	active := make(map[string]bool, len(rows))
	for _, id := range rows {
		active[id.String] = true
	}
	return active, nil
}

// HasUnarchivedWorktreeSession reports whether any unarchived session, in any state,
// still binds a workspace-scoped worktree.
func (g *GlobalDB) HasUnarchivedWorktreeSession(
	ctx context.Context,
	workspaceID string,
	worktreeID string,
) (bool, error) {
	if g == nil || g.Worktrees == nil {
		return false, fmt.Errorf("store: worktree repository is required")
	}
	if err := g.Worktrees.checkReady(ctx, "inspect bound worktree sessions"); err != nil {
		return false, err
	}
	bound, err := g.Worktrees.readQueries.HasUnarchivedWorktreeSession(ctx, sqlcgen.HasUnarchivedWorktreeSessionParams{
		WorkspaceID: strings.TrimSpace(workspaceID),
		WorktreeID:  sql.NullString{String: strings.TrimSpace(worktreeID), Valid: true},
	})
	if err != nil {
		return false, fmt.Errorf("store: inspect bound worktree sessions: %w", err)
	}
	return bound != 0, nil
}

// HasOtherActiveWorktreeSession excludes only the exact managed-delivery caller.
func (g *GlobalDB) HasOtherActiveWorktreeSession(
	ctx context.Context,
	workspaceID, worktreeID, sessionID string,
) (bool, error) {
	if g == nil || g.Worktrees == nil {
		return false, fmt.Errorf("store: worktree repository is required")
	}
	if err := g.Worktrees.checkReady(ctx, "inspect other worktree sessions"); err != nil {
		return false, err
	}
	var found bool
	err := g.Worktrees.readDB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM sessions WHERE workspace_id=? AND worktree_id=? AND id<>? AND state IN ('starting','active','stopping'))`, workspaceID, worktreeID, sessionID).
		Scan(&found)
	if err != nil {
		return false, fmt.Errorf("store: inspect other worktree sessions: %w", err)
	}
	return found, nil
}

func (g *GlobalDB) SideSessionWorktreeBinding(
	ctx context.Context, workspaceID, worktreeID string, activeOnly bool,
) (string, string, error) {
	if g == nil || g.Worktrees == nil {
		return "", "", fmt.Errorf("store: worktree repository is required")
	}
	if err := g.Worktrees.checkReady(ctx, "inspect side worktree binding"); err != nil {
		return "", "", err
	}
	binding, err := g.Worktrees.readQueries.FindSideSessionWorktreeBinding(
		ctx,
		sqlcgen.FindSideSessionWorktreeBindingParams{
			WorkspaceID: strings.TrimSpace(
				workspaceID,
			),
			WorktreeID: sql.NullString{String: strings.TrimSpace(worktreeID), Valid: true},
			ActiveOnly: activeOnly,
		},
	)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil
	}
	if err != nil {
		return "", "", fmt.Errorf("store: inspect side worktree binding: %w", err)
	}
	return binding.ID, binding.ParentSessionID.String, nil
}
