package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"github.com/compozy/compozy/internal/tools"
)

// matchHeldApproval runs in the same write transaction as the insert.
// A late timer cannot leave a stale pending row in the unique index.
func matchHeldApproval(
	ctx context.Context,
	q *sqlcgen.Queries,
	r tools.ApprovalRequest,
	now time.Time,
) (sqlcgen.ToolApprovalPending, bool, error) {
	var empty sqlcgen.ToolApprovalPending
	instance, err := q.GetAgentInstance(ctx, r.InstanceID)
	if errors.Is(err, sql.ErrNoRows) {
		return empty, false, tools.ErrApprovalNotFound
	}
	if err != nil {
		return empty, false, err
	}
	if instance.ProfileID != r.ProfileID || instance.ArchivedAt.Valid {
		return empty, false, tools.ErrApprovalNotFound
	}
	row, err := q.GetMatchingHeldApproval(ctx, sqlcgen.GetMatchingHeldApprovalParams{
		ProfileID:     r.ProfileID,
		SessionID:     nullableApprovalString(r.SessionID),
		InstanceID:    nullableApprovalString(r.InstanceID),
		Origin:        string(r.Origin),
		ExecutorKey:   r.ExecutorKey,
		RequestDigest: r.RequestDigest,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return empty, false, nil
	}
	if err != nil {
		return empty, false, err
	}
	if row.WorkspaceID.String != r.WorkspaceID {
		return empty, false, tools.ErrApprovalNotFound
	}
	if row.GrantState.String == "ready" && row.GrantExpiresAt.Valid && row.GrantExpiresAt.Int64 <= now.UnixMilli() {
		err = q.ExpireHeldReadyGrant(
			ctx,
			sqlcgen.ExpireHeldReadyGrantParams{ApprovalID: row.ApprovalID, NowMs: nullableMillis(now)},
		)
		return empty, false, err
	}
	if row.ApprovalStatus == string(tools.ApprovalPending) && row.ExpiresAt <= now.UnixMilli() {
		expired, err := q.ResolvePendingToolApproval(ctx, sqlcgen.ResolvePendingToolApprovalParams{
			ApprovalID:     row.ApprovalID,
			ApprovalStatus: string(tools.ApprovalTimedOut),
			ResolvedAt:     nullableMillis(now),
			DecidedBy:      globalDBActorSystem,
		})
		return expired, false, err
	}
	return row, true, nil
}

func (g *ApprovalPendingRepo) ListHeldApprovals(
	ctx context.Context,
	f tools.ApprovalFilter,
) ([]tools.ApprovalStatus, error) {
	if err := g.checkReady(ctx, "list held approvals"); err != nil {
		return nil, err
	}
	profile, err := tools.ApprovalProfile(ctx)
	if err != nil {
		return nil, err
	}
	if f.State == "" {
		f.State = string(tools.ApprovalPending)
	}
	rows, err := g.readQueries.ListHeldApprovals(ctx, sqlcgen.ListHeldApprovalsParams{
		ProfileID:      profile,
		InstanceID:     nullableApprovalString(f.InstanceID),
		SessionID:      nullableApprovalString(f.SessionID),
		ApprovalStatus: f.State,
	})
	if err != nil {
		return nil, fmt.Errorf("store: list held approvals: %w", err)
	}
	return toolApprovalStatusesFromRows(rows)
}

// ClaimHostedApproval fences the external effect, after revalidation and before dispatch.
func (g *ApprovalPendingRepo) ClaimHostedApproval(ctx context.Context, id string, now time.Time) error {
	if err := g.checkReady(ctx, "claim hosted approval"); err != nil {
		return err
	}
	if now.IsZero() {
		return tools.ErrApprovalInvalid
	}
	if err := g.requireApprovalOwner(ctx, id); err != nil {
		return err
	}
	return g.executeWriteQuery(
		ctx,
		"globaldb.ClaimHostedApproval",
		func(ctx context.Context, q *sqlcgen.Queries) error {
			n, err := q.ClaimHostedApproval(
				ctx,
				sqlcgen.ClaimHostedApprovalParams{ApprovalID: id, DispatchStartedAt: nullableMillis(now)},
			)
			if err != nil {
				return fmt.Errorf("store: claim hosted approval: %w", err)
			}
			if n == 0 {
				row, err := q.GetPendingToolApproval(ctx, id)
				if err != nil {
					return err
				}
				if row.ExecutionStatus.String == string(tools.ApprovalDispatching) && !row.DispatchStartedAt.Valid {
					return tools.ErrApprovalExecutionFailed
				}
				return tools.ErrApprovalDispatchFenced
			}
			return nil
		},
	)
}
