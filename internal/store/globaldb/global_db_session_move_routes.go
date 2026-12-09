package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func (g *SessionRepo) SessionMoveRouteByKey(ctx context.Context, key string) (store.SessionMoveRoute, bool, error) {
	if err := g.checkReady(ctx, "read move route by idempotency key"); err != nil {
		return store.SessionMoveRoute{}, false, err
	}
	row, err := g.readQueries.GetSessionMoveRouteByKey(ctx, sql.NullString{String: key, Valid: true})
	if errors.Is(err, sql.ErrNoRows) {
		return store.SessionMoveRoute{}, false, nil
	}
	if err != nil {
		return store.SessionMoveRoute{}, false, err
	}
	result, err := decodeSessionMoveRoute(row)
	return result, err == nil, err
}

func (g *SessionRepo) ListSessionMoveRoutes(ctx context.Context) ([]store.SessionMoveRoute, error) {
	if err := g.checkReady(ctx, "list move routes"); err != nil {
		return nil, err
	}
	rows, err := g.readQueries.ListSessionMoveRoutes(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]store.SessionMoveRoute, 0, len(rows))
	for _, row := range rows {
		route, err := decodeSessionMoveRoute(row)
		if err != nil {
			return nil, err
		}
		result = append(result, route)
	}
	return result, nil
}

func (g *SessionRepo) UpdateSessionMoveRoute(ctx context.Context, row store.SessionMoveRoute) error {
	if err := g.checkReady(ctx, "update move route"); err != nil {
		return err
	}
	return g.executeWriteQuery(
		ctx,
		"globaldb.UpdateSessionMoveRoute",
		func(ctx context.Context, q *sqlcgen.Queries) error {
			return q.UpdateSessionMoveRoute(ctx, sqlcgen.UpdateSessionMoveRouteParams{
				MoveID: row.MoveID, Phase: row.Phase, Attempt: row.Attempt,
				NextAttemptAt: moveTimestamp(row.NextAttemptAt), Attempts: row.Attempts,
				LastError: row.LastError, CheckpointJson: row.CheckpointJSON, UpdatedAt: store.FormatTimestamp(g.now()),
			})
		},
	)
}

func (g *SessionRepo) ListPeerSessionMoves(ctx context.Context, since time.Time) ([]store.SessionMove, error) {
	if err := g.checkReady(ctx, "list peer session moves"); err != nil {
		return nil, err
	}
	rows, err := g.readQueries.ListPeerSessionMoves(ctx, store.FormatTimestamp(since))
	if err != nil {
		return nil, err
	}
	result := make([]store.SessionMove, 0, len(rows))
	for i := range rows {
		row := &rows[i]
		move, err := decodeSessionMove(row)
		if err != nil {
			return nil, err
		}
		result = append(result, move)
	}
	return result, nil
}
