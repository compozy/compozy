package delegation

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/compozy/compozy/internal/session"

	"github.com/compozy/compozy/internal/store"
)

// Recover runs before the peer route opens. No other worker can use these entries yet.
func (t *Target) Recover(ctx context.Context) error {
	t.wake = make(chan struct{}, 1)
	rows, err := t.DB.TargetDelegations(ctx)
	if err != nil {
		return err
	}
	for i := range rows {
		row := &rows[i]
		if err := t.retryRow(ctx, row); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			t.retryRestore.Store(row.SourceComputerID+"/"+row.DelegationID, true)
			t.retry.record(ctx, slog.Default(), row.SourceComputerID+"/"+row.DelegationID, t.Now(), err)
		}
	}
	return nil
}

func (t *Target) restore(ctx context.Context, e *entry) error {
	if e.row.Phase == settled || e.row.Phase == closed {
		return nil
	}
	p := &e.progress
	if e.row.CancelRequestedAt != "" {
		_, err := t.stop(ctx, e)
		return err
	}
	if p.Slot.ID != "" && t.Now().Before(p.Slot.ExpiresAt) {
		if err := t.Slots.RestoreSlot(p.Slot); err != nil {
			return err
		}
	}
	if e.row.Phase != starting || !p.Installing {
		return nil
	}
	if p.SetupRuns >= 2 {
		return t.fail(ctx, e, errors.New("delegation: setup stopped twice"))
	}
	if err := t.rollback(ctx, e); err != nil {
		return err
	}
	p.Checkout, p.Setup, p.Installing = false, false, false
	p.Path = ""
	return t.save(ctx, e, starting, false)
}

func (t *Target) expire(ctx context.Context, row *store.TargetDelegation) error {
	last, err := store.ParseTimestamp(row.LastSeenAt)
	if err != nil || row.CancelRequestedAt == "" && t.Now().Before(last.Add(24*time.Hour)) {
		return err
	}
	unlock, err := t.locks.acquire(ctx, row.SourceComputerID+"/"+row.DelegationID)
	if err != nil {
		return err
	}
	e, err := t.load(ctx, row.SourceComputerID, row.DelegationID)
	defer e.unlock(unlock)
	if err != nil {
		return err
	}
	if e.row.CancelRequestedAt == "" && e.row.LastSeenAt != row.LastSeenAt {
		return nil
	}
	return t.stopSilent(ctx, e)
}

func (t *Target) retryRow(ctx context.Context, r *store.TargetDelegation) error {
	unlock, err := t.locks.acquire(ctx, r.SourceComputerID+"/"+r.DelegationID)
	if err != nil {
		return err
	}
	e, err := t.load(ctx, r.SourceComputerID, r.DelegationID)
	defer e.unlock(unlock)
	if err != nil {
		return err
	}
	if err := t.discardInterruptedUploads(e); err != nil {
		return err
	}
	return t.restore(ctx, e)
}

func (t *Target) childError(ctx context.Context, e *entry, err error) error {
	if !errors.Is(err, session.ErrSessionNotFound) {
		return err
	}
	return t.freeze(ctx, e, Result{Status: store.SubagentStatusFailed, Error: "The remote child session was deleted."})
}
