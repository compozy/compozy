package swarm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/compozy/compozy/sdk/go/contracts"
)

const readCancelPending = "read_cancel_pending"

// Keep the wake pointer until an in-flight admission can be reconciled with the
// reader's durable cursor. This also reserves the slot while cancellation retries.
func withdrawReadWake(ctx context.Context, c call, w wake, queueID string) (bool, error) {
	var through, covered int
	err := c.db.QueryRowContext(ctx, `SELECT m.read_seq, MAX(o.first_unread_seq, o.covered_seq)
		FROM members m JOIN outbox o ON o.id = m.outstanding_wake_id
		WHERE m.swarm_id = ? AND m.name = ? AND o.id = ?`, w.swarmID, w.target, w.id).Scan(&through, &covered)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	if err != nil || through < covered {
		return false, err
	}
	if w.state == promptAdmitted && queueID != "" {
		if w.lastError == pauseCancelPending {
			return true, nil
		}
		result, err := c.db.ExecContext(ctx, `UPDATE outbox SET last_error = ?
			WHERE id = ? AND state = 'admitted' AND attempt = ? AND idempotency_key = ?
			AND COALESCE(last_error, '') <> ?
			AND EXISTS (SELECT 1 FROM members WHERE outstanding_wake_id = outbox.id
				AND read_seq >= MAX(outbox.first_unread_seq, outbox.covered_seq))`,
			readCancelPending, w.id, w.attempt, w.key, pauseCancelPending)
		if err != nil {
			return true, fmt.Errorf("journal withdrawal of wake %d: %w", w.id, err)
		}
		marked, err := result.RowsAffected()
		if err != nil || marked == 0 {
			return false, err
		}
		var reply contracts.SessionPromptResult
		err = c.host.Request(ctx, cancelInputMethod, contracts.SessionInputTargetParams{
			WorkspaceID: c.workspace, SessionID: w.sessionID, QueueEntryID: queueID,
		}, &reply)
		if err != nil {
			// Reconciliation retains the admitted receipt and retries when the
			// queue is still pending. A running receipt settles without a cancel.
			return true, err
		}
	}
	_, err = settleWake(ctx, c.db, w, wakeSettlement{state: wakeConsumed, replayAfter: covered})
	return true, err
}

// A post can extend the coverage while the host is withdrawing the old queue
// entry. Replace that receipt in the same transaction that clears its pointer.
func reserveUnreadSuccessor(ctx context.Context, tx *sql.Tx, w wake, retiredCoverage int) error {
	var successor int64
	err := tx.QueryRowContext(ctx, `INSERT INTO outbox
		(swarm_id, target_name, first_unread_seq, covered_seq, reason, origin, state, idempotency_key, refuse_human_stop)
		SELECT o.swarm_id, m.name, o.covered_seq, o.covered_seq, o.reason, 'extension',
			CASE s.state WHEN 'paused' THEN 'held' ELSE 'pending' END,
			'reserving:' || o.swarm_id || ':' || m.name, o.refuse_human_stop
		FROM outbox o JOIN swarms s ON s.id = o.swarm_id
		JOIN members m ON m.swarm_id = o.swarm_id AND m.name = o.target_name
		WHERE o.id = ? AND o.covered_seq > MAX(m.read_seq, ?) AND m.state = 'live'
			AND m.read_seq >= o.first_unread_seq
			AND m.outstanding_wake_id IS NULL AND s.state IN ('open', 'paused')
		RETURNING id`, w.id, retiredCoverage).Scan(&successor)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("reserve successor for Swarm wake %d: %w", w.id, err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE outbox SET idempotency_key =
		'swarm:' || swarm_id || ':wake:' || id || ':' || send_epoch WHERE id = ?`, successor); err != nil {
		return fmt.Errorf("set Swarm wake %d delivery key: %w", successor, err)
	}
	_, err = tx.ExecContext(ctx, `UPDATE members SET outstanding_wake_id = ?
		WHERE swarm_id = ? AND name = ?`, successor, w.swarmID, w.target)
	if err != nil {
		return fmt.Errorf("link Swarm wake %d to member %s: %w", successor, w.target, err)
	}
	return nil
}

// A queued receipt can become the turn that just read the feed. Settle it
// before returning so a later mention can reserve a distinct wake promptly.
func reconcileReadAdmission(ctx context.Context, c call, a actor) error {
	var w wake
	err := w.scan(c.db.QueryRowContext(ctx, wakeSelect+`
		WHERE m.swarm_id = ? AND m.name = ? AND m.session_id = ? AND m.outstanding_wake_id = o.id
			AND o.reason IN ('mention', 'report') AND o.state = 'admitted'
			AND m.read_seq >= MAX(o.first_unread_seq, o.covered_seq)
			AND COALESCE(o.queue_entry_id, '') <> ''`, a.swarmID, a.name, a.sessionID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read admitted Swarm wake for %s/%s: %w", a.swarmID, a.name, err)
	}
	return refreshWakeStatus(ctx, c, w)
}
