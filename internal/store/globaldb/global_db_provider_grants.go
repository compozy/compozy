package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"github.com/compozy/compozy/internal/tools"
)

const providerGrantWaiting = "waiting"

// ReadyProviderGrant starts the clock only once, after the wake reaches its destination turn.
// Replaying a wake receipt never renews an expired or used permission.
func (r *ApprovalPendingRepo) ReadyProviderGrant(
	ctx context.Context,
	approvalID, sessionID string,
	now time.Time,
) error {
	if err := r.checkReady(ctx, "ready provider permission"); err != nil {
		return err
	}
	return r.executeWriteQuery(ctx, "ready provider permission", func(ctx context.Context, q *sqlcgen.Queries) error {
		return q.ReadyProviderGrant(ctx, sqlcgen.ReadyProviderGrantParams{
			ApprovalID: approvalID, Destination: nullableApprovalString(sessionID),
			Deadline: sql.NullInt64{Int64: now.Add(30 * time.Minute).UnixMilli(), Valid: true},
		})
	})
}

// TakeProviderGrant serializes the exact match with the wake. A waiting ticket remains available.
func (r *ApprovalPendingRepo) TakeProviderGrant(
	ctx context.Context,
	request tools.ApprovalRequest,
	now time.Time,
) (tools.ApprovalTicket, error) {
	if err := r.checkReady(ctx, "take provider permission"); err != nil {
		return tools.ApprovalTicket{}, err
	}
	return executeWriteQueryResult(
		ctx,
		r.repoBase,
		"take provider permission",
		func(ctx context.Context, q *sqlcgen.Queries) (tools.ApprovalTicket, error) {
			destination := nullableApprovalString(request.SessionID)
			instance := nullableApprovalString(request.InstanceID)
			stamp := sql.NullInt64{Int64: now.UnixMilli(), Valid: true}
			if err := q.ExpireSessionProviderGrants(
				ctx,
				sqlcgen.ExpireSessionProviderGrantsParams{Destination: destination, NowMs: stamp},
			); err != nil {
				return tools.ApprovalTicket{}, err
			}
			id, err := q.ConsumeProviderGrant(ctx, sqlcgen.ConsumeProviderGrantParams{
				Destination: destination, ProfileID: request.ProfileID, InstanceID: instance,
				ExecutorKey: request.ExecutorKey, RequestDigest: request.RequestDigest, NowMs: stamp,
			})
			if err == nil {
				return tools.ApprovalTicket{ApprovalID: id, GrantState: "used"}, nil
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return tools.ApprovalTicket{}, err
			}
			id, err = q.FindWaitingProviderGrant(ctx, sqlcgen.FindWaitingProviderGrantParams{
				Destination:   destination,
				ProfileID:     request.ProfileID,
				InstanceID:    instance,
				ExecutorKey:   request.ExecutorKey,
				RequestDigest: request.RequestDigest,
			})
			if errors.Is(err, sql.ErrNoRows) {
				return tools.ApprovalTicket{}, nil
			}
			if err != nil {
				return tools.ApprovalTicket{}, err
			}
			return tools.ApprovalTicket{ApprovalID: id, GrantState: providerGrantWaiting}, nil
		},
	)
}

// A boot sweep also settles holds left by an earlier daemon.
func settleEndedProviderApprovals(ctx context.Context, q *sqlcgen.Queries, id string, now time.Time) error {
	return q.SettleEndedProviderApprovals(ctx, sqlcgen.SettleEndedProviderApprovalsParams{
		ChildID: nullableApprovalString(id), NowMs: nullableMillis(now),
	})
}
