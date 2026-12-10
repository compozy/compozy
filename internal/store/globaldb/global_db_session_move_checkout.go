package globaldb

import (
	"context"
	"database/sql"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func (g *SessionRepo) ListMovedCheckoutMaintenance(ctx context.Context, now time.Time) ([]store.SessionMove, error) {
	return decodeMoveRows(g.readQueries.ListMovedCheckoutMaintenance(ctx, sqlcgen.ListMovedCheckoutMaintenanceParams{
		ExpiredBefore: moveTimestamp(now), Protocol: remoteproto.SessionMoveProtocol,
	}))
}

func (g *SessionRepo) ListRetainedMoveCheckouts(
	ctx context.Context,
	workspace, computer, session string,
) ([]store.SessionMove, error) {
	return decodeMoveRows(g.readQueries.ListRetainedMoveCheckouts(ctx, sqlcgen.ListRetainedMoveCheckoutsParams{
		WorkspaceID: workspace, ChainRootComputerID: computer, ChainRootSessionID: session,
	}))
}

func (g *SessionRepo) HasOtherMoveCheckoutBinding(
	ctx context.Context,
	workspace, worktree, owner string,
) (bool, error) {
	bound, err := g.readQueries.HasOtherMoveCheckoutBinding(ctx, sqlcgen.HasOtherMoveCheckoutBindingParams{
		WorkspaceID: workspace, WorktreeID: sql.NullString{String: worktree, Valid: true}, OwnerSessionID: owner,
	})
	return bound != 0, err
}

func decodeMoveRows(rows []sqlcgen.SessionMove, err error) ([]store.SessionMove, error) {
	if err != nil {
		return nil, err
	}
	moves := make([]store.SessionMove, 0, len(rows))
	for i := range rows {
		row := &rows[i]
		move, err := decodeSessionMove(row)
		if err != nil {
			return nil, err
		}
		moves = append(moves, move)
	}
	return moves, nil
}

func (g *SessionRepo) HasPreparedRetainedCheckout(ctx context.Context, workspace, sourceMove string) (bool, error) {
	reserved, err := g.readQueries.HasPreparedRetainedCheckout(ctx, sqlcgen.HasPreparedRetainedCheckoutParams{
		WorkspaceID: workspace, SourceMoveID: sourceMove,
	})
	return reserved != 0, err
}
