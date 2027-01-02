package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// The timestamp is a compare-and-swap token even when the wall clock moves back.
func advanceDelegationTime(old string, next *string) error {
	if *next > old {
		return nil
	}
	at, err := store.ParseTimestamp(old)
	if err != nil {
		return err
	}
	*next = store.FormatTimestamp(at.Add(time.Nanosecond))
	return nil
}

func delegationWrite(n int64, err error) error {
	if err != nil {
		return err
	}
	if n != 1 {
		return store.ErrDelegationConflict
	}
	return nil
}

func delegationRead(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return store.ErrDelegationNotFound
	}
	return err
}

func (g *SessionRepo) AttachedDelegation(ctx context.Context, id string) (store.SourceDelegation, error) {
	row, err := g.readQueries.GetAttachedDelegation(ctx, id)
	return store.SourceDelegation(row), delegationRead(err)
}

func (g *SessionRepo) SourceDelegation(ctx context.Context, id string) (store.SourceDelegation, error) {
	row, err := g.readQueries.GetSourceDelegation(ctx, id)
	return store.SourceDelegation(row), delegationRead(err)
}

func (g *SessionRepo) TargetDelegation(ctx context.Context, source, id string) (store.TargetDelegation, error) {
	row, err := g.readQueries.GetTargetDelegation(
		ctx,
		sqlcgen.GetTargetDelegationParams{SourceComputerID: source, DelegationID: id},
	)
	return store.TargetDelegation(row), delegationRead(err)
}

func (g *SessionRepo) SourceDelegations(ctx context.Context) ([]store.SourceDelegation, error) {
	rows, err := g.readQueries.ListSourceDelegations(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]store.SourceDelegation, len(rows))
	for i := range rows {
		result[i] = store.SourceDelegation(rows[i])
	}
	return result, nil
}

func (g *SessionRepo) HasLiveTargetDelegation(ctx context.Context, sessionID string) (bool, error) {
	return g.readQueries.HasLiveTargetDelegation(ctx, sessionID)
}

func (g *SessionRepo) TargetDelegations(ctx context.Context) ([]store.TargetDelegation, error) {
	rows, err := g.readQueries.ListTargetDelegations(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]store.TargetDelegation, len(rows))
	for i := range rows {
		result[i] = store.TargetDelegation(rows[i])
	}
	return result, nil
}

func (g *SessionRepo) InsertTargetDelegation(ctx context.Context, row *store.TargetDelegation) error {
	return g.executeWriteQuery(ctx, "admit delegation", func(ctx context.Context, q *sqlcgen.Queries) error {
		return delegationWrite(q.InsertTargetDelegation(ctx, sqlcgen.InsertTargetDelegationParams(*row)))
	})
}

func (g *SessionRepo) SaveTargetDelegation(ctx context.Context, old, next *store.TargetDelegation) error {
	return g.saveTargetDelegation(ctx, old, next, "")
}

func (g *SessionRepo) CancelSilentTargetDelegation(ctx context.Context, old, next *store.TargetDelegation) error {
	if old.LastSeenAt == "" || next.CancelRequestedAt == "" {
		return store.ErrDelegationConflict
	}
	return g.saveTargetDelegation(ctx, old, next, old.LastSeenAt)
}

func (g *SessionRepo) saveTargetDelegation(
	ctx context.Context,
	old, next *store.TargetDelegation,
	silentSince string,
) error {
	if old.DelegationID != next.DelegationID || old.SourceComputerID != next.SourceComputerID ||
		next.Revision < old.Revision || old.CancelRequestedAt != "" && next.CancelRequestedAt != old.CancelRequestedAt {
		return store.ErrDelegationConflict
	}
	if old == next {
		return store.ErrDelegationConflict
	}
	if err := advanceDelegationTime(old.UpdatedAt, &next.UpdatedAt); err != nil {
		return err
	}
	return g.executeWriteQuery(ctx, "advance target delegation", func(ctx context.Context, q *sqlcgen.Queries) error {
		return delegationWrite(q.UpdateTargetDelegation(ctx, sqlcgen.UpdateTargetDelegationParams{
			SilentSince:       silentSince,
			SourceComputerID:  old.SourceComputerID,
			DelegationID:      old.DelegationID,
			OldPhase:          old.Phase,
			OldRevision:       old.Revision,
			OldUpdatedAt:      old.UpdatedAt,
			OldCancel:         old.CancelRequestedAt,
			Phase:             next.Phase,
			RequestJSON:       next.RequestJSON,
			ProgressJSON:      next.ProgressJSON,
			SessionID:         next.SessionID,
			WorkspaceID:       next.WorkspaceID,
			WorktreeID:        next.WorktreeID,
			PartsJSON:         next.PartsJSON,
			PreparedJSON:      next.PreparedJSON,
			ReservedUntil:     next.ReservedUntil,
			CancelRequestedAt: next.CancelRequestedAt,
			Revision:          next.Revision,
			StateJSON:         next.StateJSON,
			ResultJSON:        next.ResultJSON,
			LastSeenAt:        next.LastSeenAt,
			SourceUnlinkedAt:  next.SourceUnlinkedAt,
			UpdatedAt:         next.UpdatedAt,
		}))
	})
}

// SaveSourceDelegation fences late replies before they can modify a reused roster ID.
func (g *SessionRepo) SaveSourceDelegation(ctx context.Context, old, next *store.SourceDelegation,
	apply func(*store.SessionSubagent) error) error {
	if old.DelegationID != next.DelegationID || old.SubagentID != next.SubagentID || next.Revision < old.Revision ||
		old.Attached == 0 && (apply != nil || next.Attached != 0) || old.CancelRequestedAt != "" &&
		(next.CancelRequestedAt != old.CancelRequestedAt || next.StartSentAt != old.StartSentAt) {
		return store.ErrDelegationConflict
	}
	if old == next {
		return store.ErrDelegationConflict
	}
	if err := advanceDelegationTime(old.UpdatedAt, &next.UpdatedAt); err != nil {
		return err
	}
	return g.withImmediateTransaction(ctx, "advance source delegation", func(exec globalSQLExecutor) error {
		q := sqlcgen.New(exec)
		err := delegationWrite(q.UpdateSourceDelegation(ctx, sqlcgen.UpdateSourceDelegationParams{
			DelegationID:      old.DelegationID,
			OldAttempt:        old.Attempt,
			OldAttached:       old.Attached,
			OldPhase:          old.Phase,
			OldRevision:       old.Revision,
			OldUpdatedAt:      old.UpdatedAt,
			OldCancel:         old.CancelRequestedAt,
			Attached:          next.Attached,
			ComputerID:        next.ComputerID,
			Attempt:           next.Attempt,
			Phase:             next.Phase,
			GrantJSON:         next.GrantJSON,
			RequestJSON:       next.RequestJSON,
			BundleJSON:        next.BundleJSON,
			AttemptsJSON:      next.AttemptsJSON,
			StartSentAt:       next.StartSentAt,
			Revision:          next.Revision,
			CancelRequestedAt: next.CancelRequestedAt,
			CancelReason:      next.CancelReason,
			LastContactAt:     next.LastContactAt,
			ReturnJSON:        next.ReturnJSON,
			UpdatedAt:         next.UpdatedAt,
		}))
		if err != nil || apply == nil {
			return err
		}
		return writeRemoteRoster(ctx, exec, q, old, next, apply)
	})
}

func writeRemoteRoster(
	ctx context.Context,
	exec globalSQLExecutor,
	q *sqlcgen.Queries,
	old, next *store.SourceDelegation,
	apply func(*store.SessionSubagent) error,
) error {
	row, err := readSubagent(ctx, q, old.SubagentID)
	if err != nil {
		return err
	}
	settled := row.SettledAt != nil
	if err := apply(&row); err != nil {
		return err
	}
	if settled {
		return delegationWrite(q.UpdateDelegationReturns(ctx, sqlcgen.UpdateDelegationReturnsParams{
			ID:             old.SubagentID,
			RemoteJson:     row.RemoteJSON,
			FileReturnJson: row.FileReturnJSON,
			UpdatedAt:      next.UpdatedAt,
		}))
	}
	if row.SettledAt != nil {
		row.ChildActivity = store.SubagentChildActivityStopped
		if row.Status == store.SubagentStatusCompleted {
			row.ChildActivity = store.SubagentChildActivityIdle
		}
	} else if row.Status == store.SubagentStatusRunning || row.Status == store.SubagentStatusWaiting {
		row.ChildActivity = store.SubagentChildActivityWorking
	}
	if err := delegationWrite(q.WriteDelegationRoster(ctx, sqlcgen.WriteDelegationRosterParams{
		ID:            old.SubagentID,
		RemoteJson:    row.RemoteJSON,
		PlacementJson: row.PlacementJSON, ChildActivity: row.ChildActivity.String(),
		Status:    row.Status,
		WorkState: row.WorkState,
		Progress:  row.Progress,
		Result:    subagentNullString(row.Result),
		Error:     subagentNullString(row.Error),
		ResultTruncated: subagentBool(
			row.ResultTruncated,
		),
		FileReturnJson: row.FileReturnJSON,
		Delivery:       row.Delivery,
		StartedAt: subagentNullTime(
			row.StartedAt,
		),
		SettledAt: subagentNullTime(row.SettledAt),
		UpdatedAt: next.UpdatedAt,
	})); err != nil {
		return err
	}
	if row.SettledAt != nil {
		recordCaseSubagentStatus(ctx, exec, row.ID, *row.SettledAt)
	}
	return nil
}

func (g *SessionRepo) PruneSourceDelegations(ctx context.Context, cutoff time.Time) error {
	return g.executeWriteQuery(ctx, "prune source delegations", func(ctx context.Context, q *sqlcgen.Queries) error {
		return q.PruneSourceDelegations(ctx, store.FormatTimestamp(cutoff))
	})
}

func (g *SessionRepo) DeleteExpiredTargetDelegation(ctx context.Context, row *store.TargetDelegation) error {
	return g.executeWriteQuery(
		ctx,
		"delete expired target delegation",
		func(ctx context.Context, q *sqlcgen.Queries) error {
			return delegationWrite(q.DeleteExpiredTargetDelegation(ctx, sqlcgen.DeleteExpiredTargetDelegationParams{
				SourceComputerID: row.SourceComputerID, DelegationID: row.DelegationID, UpdatedAt: row.UpdatedAt,
			}))
		},
	)
}

// Contact does not invalidate a concurrent worker's conditional write.
func (g *SessionRepo) TouchTargetDelegation(ctx context.Context, source, id, at string) error {
	return g.executeWriteQuery(ctx, "record delegation contact", func(ctx context.Context, q *sqlcgen.Queries) error {
		return q.TouchTargetDelegation(
			ctx,
			sqlcgen.TouchTargetDelegationParams{SourceComputerID: source, DelegationID: id, Contact: at},
		)
	})
}

func (g *SessionRepo) DelegationInputsToRelease(ctx context.Context) ([]store.SourceDelegation, error) {
	rows, err := g.readQueries.DelegationInputsToRelease(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]store.SourceDelegation, len(rows))
	for i := range rows {
		result[i] = store.SourceDelegation(rows[i])
	}
	return result, nil
}

func (g *SessionRepo) ExpiredTargetDelegations(
	ctx context.Context,
	cutoff time.Time,
) ([]store.TargetDelegation, error) {
	rows, err := g.readQueries.ExpiredTargetDelegations(ctx, store.FormatTimestamp(cutoff))
	if err != nil {
		return nil, err
	}
	result := make([]store.TargetDelegation, len(rows))
	for i := range rows {
		result[i] = store.TargetDelegation(rows[i])
	}
	return result, nil
}
