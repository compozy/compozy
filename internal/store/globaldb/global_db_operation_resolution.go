package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"github.com/compozy/compozy/internal/operations"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

// RecordRead stores only the verifying session ID. The read result never enters the operation history.
func (g *OperationRepo) RecordRead(ctx context.Context, read operations.Read) error {
	if read.InstanceID == "" || read.SessionID == "" {
		return nil
	}
	rows, err := g.List(ctx, read.InstanceID, operations.Uncertain)
	if err != nil {
		return err
	}
	for _, op := range rows {
		if !read.Proves(op) || slices.Contains(op.VerifiedBy, read.SessionID) {
			continue
		}
		if err := g.saveOperationProof(ctx, op.ID, read); err != nil {
			return err
		}
	}
	return nil
}

func (g *OperationRepo) saveOperationProof(ctx context.Context, id string, read operations.Read) error {
	return g.withImmediateTransaction(ctx, "record operation proof", func(exec globalSQLExecutor) error {
		q := sqlcgen.New(exec)
		row, err := q.GetUncertainOperation(
			ctx,
			sqlcgen.GetUncertainOperationParams{ID: id, InstanceID: read.InstanceID},
		)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		op, err := operationFromRow(row)
		if err != nil {
			return err
		}
		if !read.Proves(op) || slices.Contains(op.VerifiedBy, read.SessionID) {
			return nil
		}
		op.VerifiedBy = append(op.VerifiedBy, read.SessionID)
		payload, err := operationReceipt(op)
		if err != nil {
			return err
		}
		_, err = q.SaveOperationProof(
			ctx,
			sqlcgen.SaveOperationProofParams{ID: id, ReceiptJson: payload, SentAt: row.SentAt},
		)
		return err
	})
}

func (g *OperationRepo) Resolve(ctx context.Context, id string, p operations.Proof) error {
	var op operations.Operation
	err := g.withImmediateTransaction(ctx, "resolve uncertain operation", func(exec globalSQLExecutor) error {
		q := sqlcgen.New(exec)
		row, err := q.GetUncertainOperation(ctx, sqlcgen.GetUncertainOperationParams{ID: id, InstanceID: p.InstanceID})
		if err != nil {
			return err
		}
		op, err = operationFromRow(row)
		if err != nil {
			return err
		}
		if p.MobileProfileID != "" {
			matches, err := q.ListMobileUncertainOperations(ctx, sqlcgen.ListMobileUncertainOperationsParams{
				ProfileID: p.MobileProfileID, InstanceID: p.InstanceID, OperationID: id,
			})
			if err != nil {
				return err
			}
			if len(matches) != 1 {
				if op.State != operations.Uncertain {
					return operations.ErrNotUncertain
				}
				return sql.ErrNoRows
			}
		}
		op.Resolution, err = p.ResolutionFor(op)
		if err != nil {
			return err
		}
		payload, err := operationReceipt(op)
		if err != nil {
			return err
		}
		op.State, op.FinishedAt = operations.Resolved, g.now().UTC()
		n, err := q.ResolveUncertainOperation(ctx, sqlcgen.ResolveUncertainOperationParams{
			ID: id, ReceiptJson: payload, FinishedAt: sql.NullInt64{Int64: op.FinishedAt.UnixMicro(), Valid: true},
		})
		if err != nil {
			return err
		}
		if n != 1 {
			return operations.ErrNotUncertain
		}
		if p.Sent {
			twin := op
			twin.Resolution = nil
			twin.VerifiedBy = nil
			if len(twin.Receipt) == 0 {
				twin.Receipt = json.RawMessage(`{"structured":{"sent":true}}`)
			}
			receipt, err := operationReceipt(twin)
			if err != nil {
				return err
			}
			if err := q.ConfirmPreparedTwins(
				ctx,
				sqlcgen.ConfirmPreparedTwinsParams{EffectDigest: op.EffectDigest, ReceiptJson: receipt,
					FinishedAt: sql.NullInt64{Int64: op.FinishedAt.UnixMicro(), Valid: true}},
			); err != nil {
				return err
			}
		}
		return resolveOperationApprovals(ctx, q, &op, p.Sent)
	})
	if err == nil {
		g.observe(ctx, op)
	}
	return err
}

// ListMobileUncertain returns only unresolved effects with a live owner in the selected profile.
func (g *OperationRepo) ListMobileUncertain(
	ctx context.Context,
	profileID, instanceID string,
) ([]operations.Operation, error) {
	rows, err := g.readQueries.ListMobileUncertainOperations(
		ctx,
		sqlcgen.ListMobileUncertainOperationsParams{ProfileID: profileID, InstanceID: instanceID, OperationID: ""},
	)
	if err != nil {
		return nil, err
	}
	result := make([]operations.Operation, 0, len(rows))
	for _, row := range rows {
		op, err := operationFromRow(row.ExternalOperation)
		if err != nil {
			return nil, err
		}
		op.WorkspaceID = row.SessionWorkspaceID
		result = append(result, op)
	}
	return result, nil
}

func resolveOperationApprovals(
	ctx context.Context, q *sqlcgen.Queries, op *operations.Operation, sent bool,
) error {
	if op.ApprovalID == "" && len(op.PreviousApprovals) == 0 {
		return nil
	}
	params := sqlcgen.ResolveOperationApprovalParams{
		ApprovalID: op.ApprovalID,
		InstanceID: nullableApprovalString(
			op.InstanceID,
		),
		ExecutedAt: sql.NullInt64{Int64: op.FinishedAt.UnixMilli(), Valid: true},
	}
	if sent {
		params.ExecutionStatus = nullableApprovalString("completed")
		if len(op.Receipt) > 0 && json.Valid(op.Receipt) {
			params.ResultJSON = nullableApprovalString(string(op.Receipt))
		} else {
			params.ResultJSON = nullableApprovalString(`{"sent":true}`)
		}
	} else {
		params.ExecutionStatus = nullableApprovalString("failed")
		params.ErrorJson = nullableApprovalString(`{"sent":false,"code":"not_sent"}`)
	}
	ids := slices.Clone(op.PreviousApprovals)
	if op.ApprovalID != "" && !slices.Contains(ids, op.ApprovalID) {
		ids = append(ids, op.ApprovalID)
	}
	for _, approvalID := range ids {
		params.ApprovalID = approvalID
		n, err := q.ResolveOperationApproval(ctx, params)
		if err != nil {
			return err
		}
		if n == 0 {
			// Reach stores the approval in the target workspace. Deleting it leaves the caller's effect intact.
			_, lookupErr := q.GetPendingToolApproval(ctx, approvalID)
			if errors.Is(lookupErr, sql.ErrNoRows) {
				continue
			}
			if lookupErr != nil {
				return lookupErr
			}
		}
		if n != 1 {
			return operations.ErrNotUncertain
		}
	}
	return nil
}
