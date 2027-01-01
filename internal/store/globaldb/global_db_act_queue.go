package globaldb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
)

func (g *SessionRepo) ActRunForRestart(ctx context.Context, sessionID, turnID, continuationID string) (string, error) {
	if err := g.checkReady(ctx, "read interrupted Act run"); err != nil {
		return "", err
	}
	id, err := g.readQueries.GetActRunForRestart(ctx, sqlcgen.GetActRunForRestartParams{
		QueueSessionID: nullableSessionString(sessionID), TurnID: nullableSessionString(turnID),
		ContinuationID: nullableSessionString(continuationID),
	})
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

func (g *SessionRepo) AutomationActInput(ctx context.Context, runID string) (store.SessionInputQueueEntry, error) {
	if err := g.checkReady(ctx, "read Act receipt"); err != nil {
		return store.SessionInputQueueEntry{}, err
	}
	return actQueueInput(ctx, g.readQueries, runID)
}

func actQueueInput(ctx context.Context, q *sqlcgen.Queries, runID string) (store.SessionInputQueueEntry, error) {
	owner, err := q.GetActQueueOwner(ctx, runID)
	if err != nil {
		return store.SessionInputQueueEntry{}, fmt.Errorf("store: read running Act owner: %w", err)
	}
	if !owner.QueueSessionID.Valid {
		return store.SessionInputQueueEntry{}, nil
	}
	row, err := q.GetSyntheticReceiptInput(ctx, sqlcgen.GetSyntheticReceiptInputParams{
		SessionID: owner.QueueSessionID.String, MessageID: owner.QueueMessageID.String,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return store.SessionInputQueueEntry{
			SessionID: owner.QueueSessionID.String, MessageID: owner.QueueMessageID.String, TurnID: owner.TurnID.String,
		}, nil
	}
	if err != nil {
		return store.SessionInputQueueEntry{}, err
	}
	if row.TurnID != owner.TurnID.String {
		return store.SessionInputQueueEntry{}, errors.New("store: Act receipt turn mismatch")
	}
	return sessionInputQueueFromGenerated(&row)
}

func (g *SessionRepo) EnqueueAutomationActInput(
	ctx context.Context,
	runID, interruptedTurn string,
	previous *store.SessionInputQueueEntry,
	req store.SessionInputQueueInsert,
) (store.SessionInputQueueEntry, error) {
	var entry store.SessionInputQueueEntry
	if err := g.checkReady(ctx, "enqueue Act turn"); err != nil {
		return entry, err
	}
	req = req.Normalize()
	if err := validateActInput(runID, &req); err != nil {
		return entry, err
	}
	err := g.withImmediateTransaction(ctx, "enqueue Act turn", func(exec globalSQLExecutor) error {
		q := sqlcgen.New(exec)
		current, err := actQueueInput(ctx, q, runID)
		if err != nil {
			return err
		}
		if interruptedTurn != "" && (current.TurnID != interruptedTurn || current.SessionID != req.SessionID) {
			return errors.New("store: interrupted Act turn changed")
		}
		if current.Status == store.SessionInputQueueStatusDispatching ||
			(interruptedTurn == "" && (current.Status == store.SessionInputQueueStatusSent ||
				(current.Status == store.SessionInputQueueStatusQueued && current.SessionID == req.SessionID))) {
			entry = current
			return nil
		}
		// The session event lookup cannot run under the global writer. Fence its result against the exact entry.
		if !sameSyntheticReceipt(previous, &current) {
			return errors.New("store: synthetic receipt changed during recovery")
		}
		entry, err = replaceSyntheticReceiptInput(ctx, exec, &current, req)
		if err != nil {
			return err
		}
		changed, err := q.BindActQueueReceipt(ctx, sqlcgen.BindActQueueReceiptParams{
			ID: runID, QueueSessionID: nullableSessionString(req.SessionID),
			QueueMessageID: nullableSessionString(req.MessageID), TurnID: nullableSessionString(req.TurnID),
		})
		if err != nil {
			return err
		}
		if changed != 1 {
			return errors.New("store: Act run does not own the destination session")
		}
		if interruptedTurn != "" {
			return claimActInterruption(ctx, exec, interruptedTurn, &entry, req.Now)
		}
		return nil
	})
	if err != nil {
		return store.SessionInputQueueEntry{}, err
	}
	g.observeHeldInstanceInput(ctx, &entry)
	return entry, nil
}

func replaceSyntheticReceiptInput(ctx context.Context, exec globalSQLExecutor, old *store.SessionInputQueueEntry,
	req store.SessionInputQueueInsert) (store.SessionInputQueueEntry, error) {
	var empty store.SessionInputQueueEntry
	q := sqlcgen.New(exec)
	if old.Status == store.SessionInputQueueStatusQueued {
		if err := q.CancelSessionInput(ctx, sqlcgen.CancelSessionInputParams{
			ID: old.ID, SessionID: old.SessionID, CanceledStatus: store.SessionInputQueueStatusCanceled,
			Now: nullableSessionTime(req.Now), UpdatedAt: store.FormatTimestamp(req.Now),
		}); err != nil {
			return empty, err
		}
	}
	generation, err := q.GetSessionInputGeneration(ctx, req.SessionID)
	if err != nil {
		return empty, err
	}
	req.SessionGeneration = generation
	if err := checkSessionInputQueueCap(ctx, exec, req); err != nil {
		return empty, err
	}
	return insertSessionInputQueueEntry(ctx, exec, req)
}

func validateActInput(runID string, req *store.SessionInputQueueInsert) error {
	if err := req.Validate(); err != nil {
		return err
	}
	if err := validateCallerOwnedQueueIdentity(*req); err != nil {
		return err
	}
	if runID == "" || req.MessageID != "job:"+runID || req.OwnerKind != store.SessionInputOwnerSynthetic ||
		req.HumanIngress || req.OriginClass != store.SessionInputOriginClassSynthetic ||
		req.SyntheticPrompt.CoalescedWakes() != 0 {
		return errors.New("store: invalid Act prompt identity")
	}
	return nil
}

func sameSyntheticReceipt(previous, current *store.SessionInputQueueEntry) bool {
	return previous != nil && previous.ID == current.ID && previous.TurnID == current.TurnID &&
		previous.Status == current.Status
}

// Explicit cancellation must close the owner before recovery can replace the receipt.
// Moving an input between sessions uses CancelSessionInput directly and keeps the owner.
func cancelQueuedAct(
	ctx context.Context,
	q *sqlcgen.Queries,
	entry *store.SessionInputQueueEntry,
	now time.Time,
) error {
	if entry.OwnerKind != store.SessionInputOwnerSynthetic || !strings.HasPrefix(entry.MessageID, "job:") {
		return nil
	}
	return q.CancelQueuedAct(ctx, sqlcgen.CancelQueuedActParams{
		QueueSessionID: nullableSessionString(entry.SessionID), QueueMessageID: nullableSessionString(entry.MessageID),
		TurnID: nullableSessionString(entry.TurnID), EndedAt: nullableSessionTime(now),
	})
}
