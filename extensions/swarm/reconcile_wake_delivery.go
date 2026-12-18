package swarm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/compozy/compozy/sdk/go/contracts"
)

func recoverAbandonedWakes(
	ctx context.Context,
	c call,
	swarmID string,
	catalog map[string]contracts.AnnotatedSessionSummary,
) error {
	ids, err := abandonedWakeIDs(ctx, c.db, swarmID)
	if err != nil {
		return fmt.Errorf("list abandoned wakes for %s: %w", swarmID, err)
	}
	if len(ids) == 0 {
		return nil
	}
	// Serialize the recovered deliveries with pause/resume/stop, while leaving
	// the lifecycle gate free for ordinary reads and posts during host calls.
	release, err := c.db.controls.lock(ctx, swarmID)
	if err != nil {
		return err
	}
	defer release()
	ctx, cancel := context.WithTimeout(ctx, c.db.limits().wakeBatch)
	defer cancel()
	// Reconciliation cannot borrow the invocation that triggered the refresh.
	c.invocation = ""
	var result error
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return errors.Join(result, err)
		}
		w, claimed, err := claimAbandonedWake(ctx, c.db, swarmID, id, catalog)
		if claimed {
			_, err = sendClaimedWake(ctx, c, w)
		}
		if err != nil {
			result = errors.Join(result, fmt.Errorf("recover Swarm wake %d: %w", id, err))
		}
	}
	return result
}

func claimAbandonedWake(ctx context.Context, db *swarmStore, swarmID string, id int64,
	catalog map[string]contracts.AnnotatedSessionSummary,
) (wake, bool, error) {
	unlock, err := db.lockLifecycle(ctx, swarmID)
	if err != nil {
		return wake{}, false, fmt.Errorf("acquire lifecycle lock for wake %d: %w", id, err)
	}
	defer unlock()
	w, err := loadWake(ctx, db, id)
	if errors.Is(err, sql.ErrNoRows) {
		return wake{}, false, nil
	}
	if err != nil {
		return w, false, fmt.Errorf("load abandoned wake %d: %w", id, err)
	}
	if w.state != promptPending && w.state != wakeHeld {
		return w, false, err
	}
	if w.lastError == sessionInLater {
		row, available := catalog[w.sessionID]
		if !available || row.Later {
			return w, false, nil
		}
	}
	// Resume authorizes held notices. A pending invocation still needs
	// the original sender reservation, even if recovery itself stops.
	if w.state == wakeHeld && w.lastError != sessionInLater {
		w.origin = extensionWakeOrigin
	}
	ok, err := claimWake(ctx, db, &w)
	return w, ok, err
}
