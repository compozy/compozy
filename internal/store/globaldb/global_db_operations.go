package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sync/atomic"
	"time"

	"github.com/compozy/compozy/internal/operations"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"github.com/compozy/compozy/internal/tools"
)

type OperationRepo struct {
	*repoBase
	observer atomic.Pointer[func(context.Context, operations.Operation)]
}

var _ operations.Recorder = (*OperationRepo)(nil)

func (g *GlobalDB) Operations() *OperationRepo { return g.ApprovalPendingRepo.operations }

func (g *OperationRepo) SetObserver(fn func(context.Context, operations.Operation)) {
	g.observer.Store(&fn)
}

func (g *OperationRepo) observe(ctx context.Context, op operations.Operation) {
	if op.ID == "" {
		return
	}
	if fn := g.observer.Load(); fn != nil && *fn != nil {
		(*fn)(ctx, op)
	}
}

type effectReceipt struct {
	Server            string                 `json:"server"`
	Target            string                 `json:"target,omitempty"`
	Content           string                 `json:"content,omitempty"`
	ReadTool          string                 `json:"read_tool,omitempty"`
	RepeatKey         string                 `json:"repeat_key,omitempty"`
	KeyPath           string                 `json:"key_path,omitempty"`
	RepeatUpdate      bool                   `json:"repeat_update,omitempty"`
	Receipt           json.RawMessage        `json:"receipt,omitempty"`
	VerifiedBy        []string               `json:"verified_by,omitempty"`
	PreviousApprovals []string               `json:"previous_approvals,omitempty"`
	Resolution        *operations.Resolution `json:"resolution,omitempty"`
}

func operationReceipt(op operations.Operation) (sql.NullString, error) {
	b, err := json.Marshal(
		effectReceipt{Server: op.Server, Target: op.Target, Content: op.Content, ReadTool: op.ReadTool,
			RepeatKey: op.RepeatKey, KeyPath: op.KeyPath, RepeatUpdate: op.RepeatUpdate, Receipt: op.Receipt,
			VerifiedBy: op.VerifiedBy, PreviousApprovals: op.PreviousApprovals, Resolution: op.Resolution},
	)
	return nullableApprovalString(string(b)), err
}

func operationFromRow(row sqlcgen.ExternalOperation) (operations.Operation, error) {
	var data effectReceipt
	if row.ReceiptJson.Valid {
		if err := json.Unmarshal([]byte(row.ReceiptJson.String), &data); err != nil {
			return operations.Operation{}, err
		}
	}
	op := operations.Operation{
		ID:                row.ID,
		SessionID:         row.SessionID,
		InstanceID:        row.InstanceID,
		ToolID:            row.ToolID,
		Account:           row.Account,
		EffectDigest:      row.EffectDigest,
		RequestKey:        row.RequestKey,
		ApprovalID:        row.ApprovalID.String,
		State:             operations.State(row.State),
		CreatedAt:         time.UnixMicro(row.CreatedAt).UTC(),
		Server:            data.Server,
		Target:            data.Target,
		Content:           data.Content,
		RepeatKey:         data.RepeatKey,
		ReadTool:          data.ReadTool,
		Receipt:           data.Receipt,
		VerifiedBy:        data.VerifiedBy,
		KeyPath:           data.KeyPath,
		RepeatUpdate:      data.RepeatUpdate,
		PreviousApprovals: data.PreviousApprovals,
		Resolution:        data.Resolution,
	}
	if row.SentAt.Valid {
		op.SentAt = time.UnixMicro(row.SentAt.Int64).UTC()
	}
	if row.FinishedAt.Valid {
		op.FinishedAt = time.UnixMicro(row.FinishedAt.Int64).UTC()
	}
	return op, nil
}

func operationRows(rows []sqlcgen.ExternalOperation) ([]operations.Operation, error) {
	out := make([]operations.Operation, 0, len(rows))
	for _, row := range rows {
		op, err := operationFromRow(row)
		if err != nil {
			return nil, err
		}
		out = append(out, op)
	}
	return out, nil
}

func (g *OperationRepo) Get(ctx context.Context, id string) (operations.Operation, error) {
	row, err := g.readQueries.GetExternalOperation(ctx, id)
	if err != nil {
		return operations.Operation{}, err
	}
	return operationFromRow(row)
}

func (g *OperationRepo) List(
	ctx context.Context,
	instanceID string,
	state operations.State,
) ([]operations.Operation, error) {
	rows, err := g.readQueries.ListExternalOperations(
		ctx,
		sqlcgen.ListExternalOperationsParams{InstanceID: instanceID, FilterState: string(state)},
	)
	if err != nil {
		return nil, err
	}
	return operationRows(rows)
}

func (g *OperationRepo) Prepare(ctx context.Context, op operations.Operation) (operations.Operation, error) {
	if err := validateOperationRequest(&op); err != nil {
		return operations.Operation{}, err
	}
	var result operations.Operation
	created := false
	err := g.executeWriteQuery(ctx, "prepare external operation", func(ctx context.Context, q *sqlcgen.Queries) error {
		previous, err := q.FindOperationRequest(ctx, op.RequestKey)
		if err == nil {
			if previous.EffectDigest != op.EffectDigest || previous.SessionID != op.SessionID {
				return operations.ErrTransition
			}
			result, err = operationFromRow(previous)
			if err != nil {
				return err
			}
			switch result.State {
			case operations.Confirmed, operations.Prepared:
				return nil
			case operations.Resolved:
				return operations.ErrTransition
			case operations.Failed:
			default:
				return activeRequest(op, result)
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		active, err := q.FindActiveEffect(ctx, op.EffectDigest)
		if err == nil {
			result, err = operationFromRow(active)
			if err != nil {
				return err
			}
			return activeRequest(op, result)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		payload, err := operationReceipt(op)
		if err != nil {
			return err
		}
		now := g.now().UTC().UnixMicro()
		var row sqlcgen.ExternalOperation
		if previous.ID != "" {
			row, err = q.ResetFailedOperation(
				ctx,
				sqlcgen.ResetFailedOperationParams{ID: previous.ID, ReceiptJson: payload, CreatedAt: now},
			)
		} else {
			id, idErr := store.NewID("op")
			if idErr != nil {
				return idErr
			}
			row, err = q.PrepareExternalOperation(ctx, sqlcgen.PrepareExternalOperationParams{
				ID:           id,
				SessionID:    op.SessionID,
				InstanceID:   op.InstanceID,
				ToolID:       op.ToolID,
				Account:      op.Account,
				EffectDigest: op.EffectDigest,
				RequestKey:   op.RequestKey,
				ApprovalID:   nullableApprovalString(op.ApprovalID),
				ReceiptJson:  payload,
				CreatedAt:    now,
			})
		}
		if err != nil {
			return err
		}
		created = true
		result, err = operationFromRow(row)
		return err
	})
	if err == nil && created {
		g.observe(ctx, result)
	}
	return result, err
}

func activeRequest(request, existing operations.Operation) error {
	if request.CanRepeat(existing) {
		return nil
	}
	return operations.ErrUncertain
}

func (g *OperationRepo) MarkSent(ctx context.Context, id string) error {
	return g.send(ctx, operations.Operation{ID: id}, false)
}

func (g *OperationRepo) Reclaim(ctx context.Context, op operations.Operation) error {
	return g.send(ctx, op, true)
}

func (g *OperationRepo) send(ctx context.Context, requested operations.Operation, retry bool) error {
	var sent operations.Operation
	err := g.executeWriteQuery(ctx, "claim external operation", func(ctx context.Context, q *sqlcgen.Queries) error {
		row, err := q.GetExternalOperation(ctx, requested.ID)
		if err != nil {
			return err
		}
		current, err := operationFromRow(row)
		if err != nil {
			return err
		}
		switch current.State {
		case operations.Confirmed:
			return operations.ErrConfirmed
		case operations.Prepared:
			if retry {
				return operations.ErrTransition
			}
		case operations.Uncertain:
			if !retry || !requested.CanRepeat(current) || !requested.SentAt.Equal(current.SentAt) {
				return operations.ErrUncertain
			}
			if err := checkOperationRetryOwner(ctx, q, &current, &requested); err != nil {
				return err
			}
			applyOperationRetry(&current, &requested)
		case operations.Sent:
			return operations.ErrUncertain
		default:
			return operations.ErrTransition
		}
		payload, err := operationReceipt(current)
		if err != nil {
			return err
		}
		now := g.now().UTC()
		if current.ApprovalID != "" {
			n, err := q.ClaimHostedApproval(
				ctx,
				sqlcgen.ClaimHostedApprovalParams{
					ApprovalID:        current.ApprovalID,
					DispatchStartedAt: nullableMillis(now),
				},
			)
			if err != nil {
				return err
			}
			if n != 1 {
				return tools.ErrApprovalDispatchFenced
			}
		}
		updated, err := q.SendExternalOperation(ctx, sqlcgen.SendExternalOperationParams{
			SentAt: operationTime(
				now,
			),
			SessionID:     current.SessionID,
			ApprovalID:    nullableApprovalString(current.ApprovalID),
			ReceiptJson:   payload,
			ID:            current.ID,
			PreviousState: row.State,
		})
		if errors.Is(err, sql.ErrNoRows) {
			return operations.ErrUncertain
		}
		if err != nil {
			return err
		}
		sent, err = operationFromRow(updated)
		return err
	})
	if err == nil {
		g.observe(ctx, sent)
	}
	return err
}

func applyOperationRetry(current, requested *operations.Operation) {
	current.SessionID = requested.SessionID
	if current.ApprovalID != "" && current.ApprovalID != requested.ApprovalID {
		current.PreviousApprovals = append(current.PreviousApprovals, current.ApprovalID)
	}
	current.ApprovalID = requested.ApprovalID
	current.VerifiedBy = nil
	current.Receipt = nil
}

func checkOperationRetryOwner(ctx context.Context, q *sqlcgen.Queries, current, requested *operations.Operation) error {
	if requested.InstanceID != current.InstanceID || requested.ToolID != current.ToolID || requested.SessionID == "" {
		return operations.ErrTransition
	}
	count, err := q.CountOperationRetryOwners(ctx, sqlcgen.CountOperationRetryOwnersParams{
		SessionID: nullableApprovalString(requested.SessionID), InstanceID: current.InstanceID,
		ApprovalID: requested.ApprovalID, ToolID: current.ToolID,
	})
	if err != nil {
		return err
	}
	if count != 1 {
		return operations.ErrTransition
	}
	return nil
}

func operationTime(t time.Time) sql.NullInt64 {
	return sql.NullInt64{Int64: t.UTC().UnixMicro(), Valid: true}
}

func (g *OperationRepo) Active(ctx context.Context, digest string) (operations.Operation, error) {
	row, err := g.readQueries.FindActiveEffect(ctx, digest)
	if errors.Is(err, sql.ErrNoRows) {
		return operations.Operation{}, nil
	}
	if err != nil {
		return operations.Operation{}, err
	}
	return operationFromRow(row)
}

func validateOperationRequest(op *operations.Operation) error {
	if op.InstanceID == "" || op.SessionID == "" || op.ToolID == "" || op.RequestKey == "" || op.EffectDigest == "" {
		return operations.ErrTransition
	}
	return nil
}
