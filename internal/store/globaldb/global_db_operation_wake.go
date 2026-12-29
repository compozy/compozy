package globaldb

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/operations"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func readOperationWake(
	ctx context.Context,
	q *sqlcgen.Queries,
	id string,
) (store.ApprovalWake, store.SessionInputQueueEntry, error) {
	var w store.ApprovalWake
	var input store.SessionInputQueueEntry
	row, err := q.GetOperationWake(ctx, strings.TrimPrefix(id, store.OperationWakePrefix))
	if errors.Is(err, sql.ErrNoRows) {
		return w, input, nil
	}
	if err != nil {
		return w, input, err
	}
	var envelope struct {
		Resolution *operations.Resolution `json:"resolution"`
	}
	if err := json.Unmarshal([]byte(row.ReceiptJson.String), &envelope); err != nil {
		return w, input, err
	}
	r := envelope.Resolution
	if r == nil || r.By != globalDBActorHuman {
		return w, input, nil
	}
	w = store.ApprovalWake{
		ID:            id,
		Origin:        "operation",
		SessionID:     row.SessionID,
		Executor:      row.ToolID,
		Decision:      "not_sent",
		Target:        row.Target,
		State:         r.WakeState,
		WakeSessionID: r.WakeSessionID,
		Paused:        row.InstanceState != instanceStateActive,
	}
	if r.Sent {
		w.Decision = "sent"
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

func bindResultWake(ctx context.Context, q *sqlcgen.Queries, id, sessionID string) (int64, error) {
	if op, ok := strings.CutPrefix(id, store.OperationWakePrefix); ok {
		return q.BindOperationWake(ctx, sqlcgen.BindOperationWakeParams{ID: op, SessionID: sessionID})
	}
	return q.BindApprovalWake(
		ctx,
		sqlcgen.BindApprovalWakeParams{ApprovalID: id, SessionID: nullableSessionString(sessionID)},
	)
}
