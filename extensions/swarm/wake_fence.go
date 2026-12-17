package swarm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

const (
	pauseCancelPending = "pause_cancel"
	cancelInputMethod  = sdk.HostAPIMethod(contracts.HostAPIMethodSessionsInputsCancel)
)

func takeBackQueuedWakes(ctx context.Context, c call, id string) error {
	wakes, err := pauseCandidates(ctx, c.db, id)
	if err != nil {
		return err
	}
	var result error
	for _, w := range wakes {
		checkCtx, cancel := context.WithTimeout(ctx, wakeHostTimeout)
		result = errors.Join(result, takeBackWake(checkCtx, c, w))
		cancel()
	}
	return result
}

func pauseCandidates(ctx context.Context, db *swarmStore, id string) (wakes []wake, err error) {
	// A read in an older turn can consume a wake that the daemon still has queued.
	rows, err := db.QueryContext(ctx, wakeSelect+` WHERE o.swarm_id = ? AND o.reason IN ('mention', 'report')
		AND EXISTS (SELECT 1 FROM swarms WHERE id = o.swarm_id AND state = 'paused')
		AND (o.state = 'sending' OR (o.state IN ('admitted', 'consumed')
			AND COALESCE(o.queue_entry_id, '') <> '' AND COALESCE(o.turn_id, '') = ''))
		ORDER BY o.id`, id)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var w wake
		if err := w.scan(rows); err != nil {
			return nil, err
		}
		wakes = append(wakes, w)
	}
	return wakes, rows.Err()
}

func takeBackWake(ctx context.Context, c call, w wake) error {
	current, err := promptStatus(ctx, c, w)
	if isMissingWakeSession(err) {
		_, err = settleWake(ctx, c.db, w, wakeSettlement{state: wakeCanceled, reason: stateRetired})
		return err
	}
	if err != nil {
		return err
	}
	if current.State == promptStateCanceled && w.lastError == pauseCancelPending {
		return holdCanceledWake(ctx, c.db, w)
	}
	if current.State != promptStateQueued || current.TurnID != "" {
		return recordUnqueuedWake(ctx, c.db, w, current)
	}
	if current.QueueEntryID == "" {
		return fmt.Errorf("swarm wake %d is queued without an entry ID", w.id)
	}
	updated, err := c.db.ExecContext(ctx, `UPDATE outbox SET last_error = ?, queue_entry_id = ?
		WHERE id = ? AND idempotency_key = ? AND attempt = ? AND state IN ('sending', 'admitted', 'consumed')
		AND EXISTS (SELECT 1 FROM swarms WHERE id = outbox.swarm_id AND state = 'paused')`,
		pauseCancelPending, current.QueueEntryID, w.id, w.key, w.attempt)
	if err != nil {
		return err
	}
	if count, err := updated.RowsAffected(); err != nil || count == 0 {
		return err
	}
	return cancelSwarmInput(ctx, c, w, current.QueueEntryID)
}

func recordUnqueuedWake(
	ctx context.Context,
	db *swarmStore,
	w wake,
	current contracts.SessionPromptStatusResult,
) error {
	switch current.State {
	case turnStateRunning:
		result := admissionSettlement(current)
		result.state = w.state
		switch w.state {
		case promptSending:
			result.state = promptAdmitted
		case wakeConsumed:
			result.hopRecovered = true
		}
		_, err := settleWake(ctx, db, w, result)
		return err
	case promptStateCompleted, promptStateFailed, promptStateCanceled:
		result := admissionSettlement(current)
		result.state = wakeConsumed
		result.queueID = ""
		result.hopRecovered = current.State == promptStateCompleted
		if !result.hopRecovered {
			result.reason = string(current.State)
		}
		if _, err := settleWake(ctx, db, w, result); err != nil {
			return err
		}
		_, err := db.ExecContext(ctx, `UPDATE outbox SET queue_entry_id = NULL
			WHERE id = ? AND idempotency_key = ? AND state = 'consumed'`, w.id, w.key)
		return err
	}
	return nil
}

func cancelSwarmInput(ctx context.Context, c call, w wake, entryID string) error {
	var result contracts.SessionPromptResult
	params := contracts.SessionInputTargetParams{
		WorkspaceID: c.workspace, SessionID: w.sessionID, QueueEntryID: entryID,
	}
	err := c.host.Request(ctx, cancelInputMethod, params, &result)
	if err == nil {
		return holdCanceledWake(ctx, c.db, w)
	}
	if isMissingWakeSession(err) {
		_, err = settleWake(ctx, c.db, w, wakeSettlement{state: wakeCanceled, reason: stateRetired})
		return err
	}
	if code, _ := hostError(err); code == "session_not_active" || code == sessionInLater {
		_, err := c.db.ExecContext(ctx, `UPDATE outbox SET last_error = ?
			WHERE id = ? AND idempotency_key = ? AND last_error = ?`, code, w.id, w.key, pauseCancelPending)
		return err
	}
	// The queue can promote the entry between the status read and cancellation.
	current, checkErr := promptStatus(ctx, c, w)
	switch {
	case checkErr != nil:
		return errors.Join(err, checkErr)
	case current.State == promptStateCanceled:
		return holdCanceledWake(ctx, c.db, w)
	case current.State == turnStateRunning || current.State == promptStateCompleted || current.State == promptStateFailed:
		return recordUnqueuedWake(ctx, c.db, w, current)
	default:
		return err
	}
}

func holdCanceledWake(ctx context.Context, db *swarmStore, w wake) error {
	return db.write(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE outbox SET
			state = CASE WHEN state = 'consumed' THEN state ELSE 'held' END,
			send_epoch = send_epoch + (state <> 'consumed'), attempt = 0,
			idempotency_key = CASE WHEN state = 'consumed' THEN idempotency_key
				ELSE 'swarm:' || swarm_id || ':wake:' || id || ':' || (send_epoch + 1) END,
			settled_at = CASE WHEN state = 'consumed' THEN settled_at END,
			disposition = NULL, queue_entry_id = NULL, turn_id = NULL, last_error = NULL
			WHERE id = ? AND idempotency_key = ? AND last_error = ?`, w.id, w.key, pauseCancelPending)
		if err != nil {
			return fmt.Errorf("swarm %s: hold canceled wake %d: %w", w.swarmID, w.id, err)
		}
		if count, err := result.RowsAffected(); err != nil || count == 0 {
			return err
		}
		return clearUnconfirmedWake(ctx, tx, w)
	})
}

// The lead cannot prompt itself. Return the pointer inline and keep recovery armed until the read commits.
func resumeLeadNotice(ctx context.Context, db *swarmStore, id string) (string, error) {
	var covered int
	err := db.QueryRowContext(ctx, `UPDATE outbox SET state = 'pending'
		WHERE id = (SELECT outstanding_wake_id FROM members WHERE swarm_id = ? AND kind = 'lead')
		AND reason IN ('mention', 'report') AND state IN ('held', 'pending')
		RETURNING MAX(first_unread_seq, covered_seq)`, id).Scan(&covered)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("swarm %s: resume lead notice: %w", id, err)
	}
	return fmt.Sprintf("Read the feed through #%d with ext__swarm__read.", covered), nil
}

func deliverHeldWakes(ctx context.Context, c call, id string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.db.limits().wakeBatch)
	defer cancel()
	ids, err := heldWakeIDs(ctx, c.db, id)
	if err != nil {
		return err
	}
	var result error
	for _, wakeID := range ids {
		if err := ctx.Err(); err != nil {
			return errors.Join(result, err)
		}
		result = errors.Join(result, deliverWake(ctx, c, wakeID, wakeHeld))
	}
	return result
}

func heldWakeIDs(ctx context.Context, db *swarmStore, id string) (ids []int64, err error) {
	rows, err := db.QueryContext(ctx, "SELECT id FROM outbox WHERE swarm_id = ? AND state = 'held' ORDER BY id", id)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func cancelMemberWakes(ctx context.Context, tx *sql.Tx, id, name string) error {
	_, err := tx.ExecContext(ctx, `UPDATE outbox SET state = 'canceled', last_error = 'retired',
		settled_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE swarm_id = ? AND (? = '' OR target_name = ?) AND state IN ('pending','held','sending','admitted')`,
		id, name, name)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM provider_notice_events WHERE swarm_id = ? AND batched = 0
		AND event_key IN (SELECT 'unconfirmed:' || idempotency_key FROM outbox
			WHERE swarm_id = ? AND (? = '' OR target_name = ?) AND state = 'canceled')`, id, id, name, name); err != nil {
		return fmt.Errorf("swarm %s: clear canceled wake notices for %s: %w", id, name, err)
	}
	_, err = tx.ExecContext(ctx, `UPDATE members SET outstanding_wake_id = NULL
		WHERE swarm_id = ? AND (? = '' OR name = ?)`, id, name, name)
	return err
}
