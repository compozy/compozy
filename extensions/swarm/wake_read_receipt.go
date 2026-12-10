package swarm

import (
	"context"
	"database/sql"
	"errors"

	"github.com/compozy/compozy/sdk/go/contracts"
)

// Keep the wake pointer until an in-flight admission can be reconciled with the
// reader's durable cursor. This also reserves the slot while cancellation retries.
func withdrawReadWake(ctx context.Context, c call, w wake, queueID string) (bool, error) {
	var through int
	err := c.db.QueryRowContext(ctx, `SELECT read_seq FROM members
		WHERE swarm_id = ? AND name = ? AND outstanding_wake_id = ?`, w.swarmID, w.target, w.id).Scan(&through)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	if err != nil || through < w.firstUnread {
		return false, err
	}
	if w.state == promptAdmitted && queueID != "" {
		var reply contracts.SessionPromptResult
		err := c.host.Request(ctx, cancelInputMethod, contracts.SessionInputTargetParams{
			WorkspaceID: c.workspace, SessionID: w.sessionID, QueueEntryID: queueID,
		}, &reply)
		if err != nil {
			// Reconciliation retains the admitted receipt and retries when the
			// queue is still pending. A running receipt settles without a cancel.
			return true, err
		}
	}
	_, err = settleWake(ctx, c.db, w, wakeSettlement{state: wakeConsumed})
	return true, err
}
