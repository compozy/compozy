package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

const providerRequestOrigin = "provider_request"

func (g *SessionRepo) PendingApprovalWakes(ctx context.Context) ([]string, error) {
	if err := g.checkReady(ctx, "read pending approval wakes"); err != nil {
		return nil, err
	}
	ids, err := g.readQueries.ListApprovalWakeIDs(ctx)
	if err != nil {
		return nil, err
	}
	operations, err := g.readQueries.ListOperationWakeIDs(ctx)
	if err != nil {
		return nil, err
	}
	for _, id := range operations {
		ids = append(ids, store.OperationWakePrefix+id)
	}
	return ids, nil
}

func (g *SessionRepo) ApprovalWake(
	ctx context.Context,
	id string,
) (store.ApprovalWake, store.SessionInputQueueEntry, error) {
	return readApprovalWake(ctx, g.readQueries, id)
}

func readApprovalWake(
	ctx context.Context,
	q *sqlcgen.Queries,
	id string,
) (store.ApprovalWake, store.SessionInputQueueEntry, error) {
	if strings.HasPrefix(id, store.OperationWakePrefix) {
		return readOperationWake(ctx, q, id)
	}
	var w store.ApprovalWake
	var input store.SessionInputQueueEntry
	row, err := q.GetPendingToolApproval(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return w, input, nil
	}
	if err != nil {
		return w, input, err
	}
	if (row.WakeState != inputStatusQueued && row.WakeState != "due") ||
		(row.Origin != "hosted_tool" && row.Origin != providerRequestOrigin) {
		return w, input, nil
	}
	target, err := q.ApprovalWakeTarget(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return w, input, nil
	}
	if err != nil {
		return w, input, err
	}
	var meta struct {
		TurnID   string `json:"turn_id"`
		ToolName string `json:"tool_name"`
		CWD      string `json:"cwd"`
	}
	if err := json.Unmarshal([]byte(row.TargetJson), &meta); err != nil {
		return w, input, err
	}
	w = store.ApprovalWake{
		ID:            id,
		Origin:        row.Origin,
		Executor:      row.ExecutorKey,
		Decision:      row.ApprovalStatus,
		Note:          row.DecisionNote,
		Execution:     row.ExecutionStatus.String,
		Grant:         row.GrantState.String,
		SessionID:     row.SessionID.String,
		TurnID:        meta.TurnID,
		State:         row.WakeState,
		WakeSessionID: row.WakeSessionID.String,
		Args:          row.ArgsJson,
		Edited:        row.OriginalArgsJson.Valid,
		Result:        row.ResultJSON.String,
		Failure:       row.ErrorJson.String,
		Target:        approvalWakeDestination(&target, &row),
		Paused:        target.InstanceState != instanceStateActive,
	}
	if w.Origin == providerRequestOrigin {
		if meta.ToolName != "" {
			w.Executor = meta.ToolName
		}
		w.WorkingDirectory = meta.CWD
	}
	if w.WakeSessionID == "" {
		return w, input, nil
	}
	entry, err := q.GetSyntheticReceiptInput(
		ctx,
		sqlcgen.GetSyntheticReceiptInputParams{SessionID: w.WakeSessionID, MessageID: w.MessageID()},
	)
	if errors.Is(err, sql.ErrNoRows) {
		return w, input, nil
	}
	if err != nil {
		return w, input, err
	}
	input, err = sessionInputQueueFromGenerated(&entry)
	return w, input, err
}

func approvalWakeDestination(target *sqlcgen.ApprovalWakeTargetRow, row *sqlcgen.ToolApprovalPending) string {
	if target.SessionID.Valid && target.InstanceID != row.InstanceID {
		return ""
	}
	if target.SessionID.Valid && target.ParentSessionID.String == "" {
		return target.MainSessionID.String
	}
	// A shutdown is temporary. A provider grant must never transfer to the parent of a finished child.
	ended := target.ArchivedAt.Valid || !target.SessionID.Valid || target.State.String == "failed" ||
		target.State.String == "crashed" ||
		target.State.String == "stopped" && target.StopReason.String != string(store.StopShutdown)
	if !ended {
		return target.SessionID.String
	}
	if row.Origin == providerRequestOrigin && (row.GrantState.String == providerGrantWaiting ||
		row.GrantState.String == "ready") {
		return ""
	}
	return target.MainSessionID.String
}

func (g *SessionRepo) QueueApprovalWake(
	ctx context.Context,
	w store.ApprovalWake,
	previous *store.SessionInputQueueEntry,
	req store.SessionInputQueueInsert,
) (store.SessionInputQueueEntry, error) {
	var entry store.SessionInputQueueEntry
	req = req.Normalize()
	if err := validateApprovalWakeInput(w, &req); err != nil {
		return entry, err
	}
	err := g.withImmediateTransaction(ctx, "queue approval wake", func(exec globalSQLExecutor) error {
		q := sqlcgen.New(exec)
		active, current, err := readApprovalWake(ctx, q, w.ID)
		if err != nil {
			return err
		}
		if active != w || !sameSyntheticReceipt(previous, &current) {
			return errors.New("store: approval wake changed during recovery")
		}
		if current.Status == store.SessionInputQueueStatusSent ||
			current.Status == store.SessionInputQueueStatusDispatching ||
			current.Status == store.SessionInputQueueStatusQueued && current.SessionID == req.SessionID {
			entry = current
			return nil
		}
		entry, err = replaceSyntheticReceiptInput(ctx, exec, &current, req)
		if err != nil {
			return err
		}
		n, err := bindResultWake(ctx, q, w.ID, req.SessionID)
		if err != nil {
			return err
		}
		if n != 1 {
			return errors.New("store: approval wake lost ownership")
		}
		return nil
	})
	if err != nil {
		return store.SessionInputQueueEntry{}, err
	}
	g.observeHeldInstanceInput(ctx, &entry)
	return entry, nil
}

func (g *SessionRepo) CompleteApprovalWake(
	ctx context.Context,
	id string,
	receipt *store.SessionInputQueueEntry,
) error {
	return g.withImmediateTransaction(ctx, "complete approval wake", func(exec globalSQLExecutor) error {
		q := sqlcgen.New(exec)
		w, current, err := readApprovalWake(ctx, q, id)
		if err != nil || w.ID == "" {
			return err
		}
		if !sameSyntheticReceipt(receipt, &current) || current.ID == "" {
			return errors.New("store: approval wake receipt changed")
		}
		if op, ok := strings.CutPrefix(id, store.OperationWakePrefix); ok {
			_, err = q.CompleteOperationWake(
				ctx,
				sqlcgen.CompleteOperationWakeParams{ID: op, SessionID: current.SessionID},
			)
			return err
		}
		_, err = q.CompleteApprovalWake(
			ctx,
			sqlcgen.CompleteApprovalWakeParams{ApprovalID: id, SessionID: nullableSessionString(current.SessionID)},
		)
		return err
	})
}

func cancelArchivedApprovals(ctx context.Context, q *sqlcgen.Queries, instanceID string, now time.Time) error {
	id := nullableSessionString(instanceID)
	if err := q.CancelArchivedApprovals(
		ctx,
		sqlcgen.CancelArchivedApprovalsParams{InstanceID: id, Now: sql.NullInt64{Int64: now.UnixMilli(), Valid: true}},
	); err != nil {
		return err
	}
	return q.SuppressArchivedApprovalWakes(ctx, id)
}

func validateApprovalWakeInput(w store.ApprovalWake, req *store.SessionInputQueueInsert) error {
	if err := req.Validate(); err != nil {
		return err
	}
	if err := validateCallerOwnedQueueIdentity(*req); err != nil {
		return err
	}
	if w.ID == "" || req.MessageID != w.MessageID() || req.SessionID != w.Target ||
		req.OwnerKind != store.SessionInputOwnerSynthetic ||
		req.HumanIngress ||
		req.OriginClass != store.SessionInputOriginClassSynthetic ||
		req.SyntheticPrompt.CoalescedWakes() != 0 {
		return errors.New("store: invalid approval wake")
	}
	return nil
}

// RetryRefusedApprovalWake preserves the sent receipt but releases its binding.
// Only the latest receipt may return the wake to its durable delivery queue.
func (g *SessionRepo) RetryRefusedApprovalWake(
	ctx context.Context,
	sessionID, messageID, entryID string,
) (bool, error) {
	var changed int64
	err := g.withImmediateTransaction(ctx, "retry refused approval wake", func(exec globalSQLExecutor) error {
		q := sqlcgen.New(exec)
		current, err := q.GetSyntheticReceiptInput(
			ctx,
			sqlcgen.GetSyntheticReceiptInputParams{SessionID: sessionID, MessageID: messageID},
		)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if current.ID != entryID || current.Status != store.SessionInputQueueStatusSent {
			return nil
		}
		if op, ok := strings.CutPrefix(messageID, store.OperationWakePrefix); ok {
			changed, err = q.RetryRefusedOperationWake(
				ctx,
				sqlcgen.RetryRefusedOperationWakeParams{ID: op, SessionID: sessionID},
			)
		} else if id, ok := strings.CutPrefix(messageID, "approval:"); ok {
			changed, err = q.RetryRefusedApprovalWake(
				ctx,
				sqlcgen.RetryRefusedApprovalWakeParams{ApprovalID: id, SessionID: nullableSessionString(sessionID)},
			)
		}
		return err
	})
	return changed == 1 && err == nil, err
}
