package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func (g *SessionRepo) SessionMoveRequest(ctx context.Context, id string) (store.SessionMoveRequest, bool, error) {
	if err := g.checkReady(ctx, "read session move request"); err != nil {
		return store.SessionMoveRequest{}, false, err
	}
	return moveRequestResult(g.readQueries.GetSessionMoveRequest(ctx, id))
}

func (g *SessionRepo) ExpiredSessionMoveRequest(
	ctx context.Context,
	id string,
	archivedAt time.Time,
) (store.SessionMoveRequest, bool, error) {
	if err := g.checkReady(ctx, "read expired session move request"); err != nil {
		return store.SessionMoveRequest{}, false, err
	}
	return moveRequestResult(g.readQueries.GetExpiredSessionMoveRequest(ctx, sqlcgen.GetExpiredSessionMoveRequestParams{
		SessionID: id, ResolvedAt: moveTimestamp(archivedAt),
	}))
}

func moveRequestResult(row sqlcgen.SessionMoveRequest, err error) (store.SessionMoveRequest, bool, error) {
	if errors.Is(err, sql.ErrNoRows) {
		return store.SessionMoveRequest{}, false, nil
	}
	if err != nil {
		return store.SessionMoveRequest{}, false, err
	}
	value, err := decodeSessionMoveRequest(row)
	return value, err == nil, err
}

func (g *SessionRepo) ProposeSessionMoveRequest(
	ctx context.Context,
	proposal store.SessionMoveRequest,
) (store.SessionMoveRequest, error) {
	if err := g.checkReady(ctx, "propose session move request"); err != nil {
		return store.SessionMoveRequest{}, err
	}
	var superseded store.SessionMoveRequest
	err := g.withImmediateTransaction(ctx, "propose session move request", func(exec globalSQLExecutor) error {
		q := sqlcgen.New(exec)
		archivedAt, err := q.GetMoveProposalSessionArchive(ctx, proposal.SessionID)
		if err != nil {
			return err
		}
		if archivedAt.Valid {
			return store.ErrSessionMoveConflict
		}
		open, err := q.GetOpenSessionMoveRequest(ctx, proposal.SessionID)
		if err == nil {
			if open.Status != globalDBStatusPending {
				return store.ErrSessionMoveConflict
			}
			closed, err := q.ResolveSessionMoveRequest(ctx, sqlcgen.ResolveSessionMoveRequestParams{
				RequestID: open.RequestID, Status: globalDBStatusSuperseded, SupersededBy: proposal.RequestID,
				ResolvedAt: moveTimestamp(proposal.CreatedAt),
			})
			if err != nil {
				return err
			}
			superseded, err = decodeSessionMoveRequest(closed)
			if err != nil {
				return err
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		return q.InsertSessionMoveRequest(ctx, moveRequestParams(proposal))
	})
	return superseded, err
}

func (g *SessionRepo) ResolveSessionMoveRequest(
	ctx context.Context,
	id, status string,
	now time.Time,
) (store.SessionMoveRequest, error) {
	if err := g.checkReady(ctx, "resolve session move request"); err != nil {
		return store.SessionMoveRequest{}, err
	}
	var result store.SessionMoveRequest
	err := g.executeWriteQuery(
		ctx,
		"globaldb.ResolveSessionMoveRequest",
		func(ctx context.Context, q *sqlcgen.Queries) error {
			row, err := q.ResolveSessionMoveRequest(ctx, sqlcgen.ResolveSessionMoveRequestParams{
				RequestID: id, Status: status, ResolvedAt: moveTimestamp(now),
			})
			if errors.Is(err, sql.ErrNoRows) {
				return store.ErrSessionMoveConflict
			}
			if err != nil {
				return err
			}
			result, err = decodeSessionMoveRequest(row)
			return err
		},
	)
	return result, err
}

func (g *SessionRepo) HasUserQueueEntriesForMove(ctx context.Context, id string) (bool, error) {
	if err := g.checkReady(ctx, "read queued inputs for move"); err != nil {
		return false, err
	}
	return g.readQueries.HasUserQueueEntriesForMove(ctx, id)
}
