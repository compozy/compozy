package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func (g *SessionRepo) RenameSubagentSession(ctx context.Context, workspace, child, title string, at time.Time) error {
	return g.withImmediateTransaction(ctx, "rename subagent session", func(exec globalSQLExecutor) error {
		queries := sqlcgen.New(exec)
		childID := sql.NullString{String: child, Valid: true}
		row, err := queries.GetSubagentByChild(ctx, childID)
		if errors.Is(err, sql.ErrNoRows) {
			return store.ErrSubagentNotRenamable
		}
		if err != nil {
			return err
		}
		if row.WorkspaceID != workspace || row.Origin != store.SubagentOriginDelegated {
			return store.ErrSubagentNotRenamable
		}
		now := store.FormatTimestamp(at)
		changed, err := queries.SetSubagentSessionName(ctx, sqlcgen.SetSubagentSessionNameParams{
			WorkspaceID: workspace, ID: child, Name: sql.NullString{String: title, Valid: true}, Now: now,
		})
		if err != nil {
			return err
		}
		if changed != 1 {
			return store.ErrSubagentNotRenamable
		}
		_, err = queries.RenameDelegatedSubagentByChild(ctx, sqlcgen.RenameDelegatedSubagentByChildParams{
			WorkspaceID: workspace, ChildSessionID: childID, Title: title, Now: now,
		})
		return err
	})
}
