package globaldb

import (
	"context"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

const moveRequestStatusFailed = "failed"

// UpdateSessionMove compares the journal version and seals a committed source in the same transaction.
func (g *SessionRepo) UpdateSessionMove(
	ctx context.Context,
	row *store.SessionMove,
	previous time.Time,
	seal bool,
) error {
	if err := g.checkReady(ctx, "update session move"); err != nil {
		return err
	}
	return g.withImmediateTransaction(ctx, "update session move", func(exec globalSQLExecutor) error {
		q := sqlcgen.New(exec)
		current, err := q.GetSessionMove(ctx, row.MoveID)
		if err != nil {
			return err
		}
		if current.Role != row.Role || current.UpdatedAt != store.FormatTimestamp(previous) {
			return store.ErrSessionMoveConflict
		}
		params := sessionMoveParams(row)
		if current.ControllerSeenAt.Valid &&
			(!params.ControllerSeenAt.Valid || current.ControllerSeenAt.String > params.ControllerSeenAt.String) {
			params.ControllerSeenAt, params.ControllerComputerID = current.ControllerSeenAt, current.ControllerComputerID
		}
		count, err := q.InsertSessionMove(ctx, params)
		if err != nil {
			return err
		}
		if count != 1 {
			return store.ErrSessionMoveConflict
		}
		if row.Role == store.MoveRoleSource && current.Phase != row.Phase && (seal || row.Phase == store.MoveAborted) {
			if err := resolveMoveAdmissionRequest(ctx, q, row, seal); err != nil {
				return err
			}
		}
		if seal {
			if err := captureSessionCredentials(ctx, exec, row.SessionID); err != nil {
				return err
			}
			count, err = q.SealMovedSession(ctx, sqlcgen.SealMovedSessionParams{
				SessionID: row.SessionID, ArchivedAt: moveTimestamp(row.UpdatedAt),
			})
			if err != nil {
				return err
			}
			if count != 1 {
				return store.ErrSessionMoveConflict
			}
		}
		return nil
	})
}

func resolveMoveAdmissionRequest(
	ctx context.Context, q *sqlcgen.Queries, row *store.SessionMove, seal bool,
) error {
	status, errorCode := "moved", ""
	if !seal {
		switch row.ErrorCode {
		case remoteproto.MoveCanceledByInputCode:
			status = "dismissed_by_input"
		case "move_aborted":
			status = globalDBStatusDismissed
		default:
			status, errorCode = moveRequestStatusFailed, row.ErrorCode
		}
	}
	return q.ResolveConfirmedSessionMoveRequest(ctx, sqlcgen.ResolveConfirmedSessionMoveRequestParams{
		Status: status, ErrorCode: errorCode, SessionID: row.SessionID, MoveID: row.MoveID,
		ResolvedAt: moveTimestamp(row.UpdatedAt),
	})
}

func (g *SessionRepo) DeleteUnverifiedMoveAbort(ctx context.Context, id string) error {
	return g.executeWriteQuery(
		ctx,
		"globaldb.DeleteUnverifiedMoveAbort",
		func(ctx context.Context, q *sqlcgen.Queries) error {
			return q.DeleteUnverifiedMoveAbort(ctx, id)
		},
	)
}

func (g *SessionRepo) ListUnsettledMoveEffects(ctx context.Context) ([]store.SessionMove, error) {
	rows, err := g.readQueries.ListUnsettledMoveEffects(ctx, remoteproto.SessionMoveProtocol)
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

// TouchSessionMoveController records liveness without waiting on a long-running source freeze.
func (g *SessionRepo) TouchSessionMoveController(ctx context.Context, id, controller string, seen time.Time) error {
	if err := g.checkReady(ctx, "touch session move controller"); err != nil {
		return err
	}
	return g.executeWriteQuery(
		ctx,
		"globaldb.TouchSessionMoveController",
		func(ctx context.Context, q *sqlcgen.Queries) error {
			_, err := q.TouchSessionMoveController(ctx, sqlcgen.TouchSessionMoveControllerParams{
				MoveID: id, ControllerComputerID: controller, ControllerSeenAt: moveTimestamp(seen),
			})
			return err
		},
	)
}
