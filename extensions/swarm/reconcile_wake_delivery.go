package swarm

import (
	"context"
	"database/sql"
	"errors"

	"github.com/compozy/compozy/sdk/go/contracts"
)

func recoverAbandonedWakes(
	ctx context.Context,
	c call,
	swarmID string,
	catalog map[string]contracts.AnnotatedSessionSummary,
) error {
	ids, err := abandonedWakeIDs(ctx, c.db, swarmID)
	if err != nil || len(ids) == 0 {
		return err
	}
	// Serialize the recovered deliveries with pause/resume/stop, while leaving
	// the lifecycle gate free for ordinary reads and posts during host calls.
	release, err := c.db.controls.lock(ctx, swarmID)
	if err != nil {
		return err
	}
	defer release()
	ctx, cancel := context.WithTimeout(ctx, wakeBatchTimeout)
	defer cancel()
	var result error
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return errors.Join(result, err)
		}
		w, claimed, err := claimAbandonedWake(ctx, c.db, swarmID, id, catalog)
		if claimed {
			_, err = sendClaimedWake(ctx, c, w)
		}
		result = errors.Join(result, err)
	}
	return result
}

func claimAbandonedWake(ctx context.Context, db *swarmStore, swarmID string, id int64,
	catalog map[string]contracts.AnnotatedSessionSummary,
) (wake, bool, error) {
	unlock, err := db.lockLifecycle(ctx, swarmID)
	if err != nil {
		return wake{}, false, err
	}
	defer unlock()
	w, err := loadWake(ctx, db, id)
	if errors.Is(err, sql.ErrNoRows) {
		return wake{}, false, nil
	}
	if err != nil || w.state != promptPending && w.state != wakeHeld {
		return w, false, err
	}
	if w.lastError == "session_in_later" {
		row, available := catalog[w.sessionID]
		if !available || row.Later {
			return w, false, nil
		}
	}
	// Reconciliation sends the extension's fixed notice. It carries no user
	// content or invocation credential and keeps the original idempotency key.
	w.origin = extensionWakeOrigin
	ok, err := claimWake(ctx, db, &w)
	return w, ok, err
}
