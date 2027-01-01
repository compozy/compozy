package delegation

import (
	"context"
	"errors"
	"time"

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
		e, err := t.load(ctx, row.SourceComputerID, row.DelegationID)
		if err != nil {
			return err
		}
		if err := t.restore(ctx, e); err != nil {
			return err
		}
	}
	return nil
}

func (t *Target) restore(ctx context.Context, e *entry) error {
	if e.row.Phase == settled {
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
	if err != nil || t.Now().Before(last.Add(24*time.Hour)) {
		return err
	}
	unlock, err := t.locks.acquire(ctx, row.SourceComputerID+"/"+row.DelegationID)
	if err != nil {
		return err
	}
	defer unlock()
	e, err := t.load(ctx, row.SourceComputerID, row.DelegationID)
	if err != nil {
		return err
	}
	if e.row.LastSeenAt != row.LastSeenAt {
		return nil
	}
	_, err = t.stop(ctx, e)
	return err
}
