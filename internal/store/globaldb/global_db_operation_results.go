package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/operations"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"github.com/compozy/compozy/internal/tools"
)

func (g *OperationRepo) Finish(ctx context.Context, id string, r operations.Receipt) error {
	var finished operations.Operation
	err := g.executeWriteQuery(ctx, "finish external operation", func(ctx context.Context, q *sqlcgen.Queries) error {
		row, err := q.GetExternalOperation(ctx, id)
		if err != nil {
			return err
		}
		// The approval transaction owns this receipt after the durable send.
		if row.ApprovalID.Valid && row.State == string(operations.Sent) {
			return operations.ErrTransition
		}
		finished, err = finishOperation(ctx, q, row, r, g.now())
		return err
	})
	if err == nil {
		g.observe(ctx, finished)
	}
	return err
}

func finishOperation(
	ctx context.Context,
	q *sqlcgen.Queries,
	row sqlcgen.ExternalOperation,
	r operations.Receipt,
	now time.Time,
) (operations.Operation, error) {
	op, err := operationFromRow(row)
	if err != nil {
		return op, err
	}
	if r.BeforeSend && op.State != operations.Prepared {
		return op, operations.ErrTransition
	}
	if op.State != operations.Sent && !(op.State == operations.Prepared && r.State == operations.Failed) {
		return op, operations.ErrTransition
	}
	switch r.State {
	case operations.Confirmed, operations.Failed, operations.Uncertain:
	default:
		return op, operations.ErrTransition
	}
	op.Receipt = r.Result
	payload, err := operationReceipt(op)
	if err != nil {
		return op, err
	}
	updated, err := q.FinishExternalOperation(ctx, sqlcgen.FinishExternalOperationParams{
		ID:            row.ID,
		PreviousState: row.State,
		State:         string(r.State),
		ReceiptJson:   payload,
		FinishedAt:    operationTime(now),
	})
	if err != nil {
		return op, err
	}
	if r.State == operations.Confirmed {
		if err := q.ConfirmPreparedTwins(ctx, sqlcgen.ConfirmPreparedTwinsParams{
			EffectDigest: op.EffectDigest, ReceiptJson: payload, FinishedAt: operationTime(now),
		}); err != nil {
			return op, err
		}
		for _, approvalID := range op.PreviousApprovals {
			if err := q.ConfirmRetriedApproval(ctx, sqlcgen.ConfirmRetriedApprovalParams{
				ApprovalID: approvalID, ResultJson: nullableJSON(op.Receipt), ExecutedAt: nullableMillis(now),
			}); err != nil {
				return op, err
			}
		}
	}
	return operationFromRow(updated)
}

func finishApprovalOperation(
	ctx context.Context,
	q *sqlcgen.Queries,
	id string,
	status tools.ApprovalExecutionStatus,
	result json.RawMessage,
	now time.Time,
) (operations.Operation, error) {
	row, err := q.FindSentApprovalEffect(ctx, nullableApprovalString(id))
	if errors.Is(err, sql.ErrNoRows) {
		return operations.Operation{}, nil
	}
	if err != nil {
		return operations.Operation{}, err
	}
	state := operations.Confirmed
	switch status {
	case tools.ApprovalFailed:
		state = operations.Failed
	case tools.ApprovalUncertain:
		state = operations.Uncertain
	case tools.ApprovalCompleted:
	default:
		return operations.Operation{}, operations.ErrTransition
	}
	return finishOperation(ctx, q, row, operations.Receipt{State: state, Result: result}, now)
}

func (g *OperationRepo) Recover(ctx context.Context) ([]operations.Operation, error) {
	var recovered []operations.Operation
	err := g.executeWriteQuery(ctx, "recover external operations", func(ctx context.Context, q *sqlcgen.Queries) error {
		var err error
		recovered, err = recoverOperations(ctx, q, g.now())
		return err
	})
	if err != nil {
		return nil, err
	}
	for _, op := range recovered {
		g.observe(ctx, op)
	}
	return recovered, nil
}

func recoverOperations(ctx context.Context, q *sqlcgen.Queries, now time.Time) ([]operations.Operation, error) {
	rows, err := q.RecoverSentOperations(ctx, operationTime(now))
	if err != nil {
		return nil, err
	}
	if err := q.PruneExternalOperations(ctx, now.Add(-30*24*time.Hour).UnixMicro()); err != nil {
		return nil, err
	}
	return operationRows(rows)
}
