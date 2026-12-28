package swarm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

const (
	wakeHeld      = "held"
	wakeConsumed  = "consumed"
	wakeRefused   = "refused"
	wakeLost      = "lost"
	wakeCanceled  = "canceled"
	wakeUncertain = "uncertain"
)

type wake struct {
	id, stopSeq                    int64
	restarts, attempt, firstUnread int
	swarmID, target, sessionID     string
	key, state, author, lastError  string
	origin                         string
	resumed                        bool
	refuseHumanStop                bool
	operatorStopped                bool
}

type wakeSettlement struct {
	state, reason                string
	disposition, turnID, queueID string
	replayAfter                  int
	hopRecovered                 bool
	background                   bool
	// unsent marks an attempt that the host refused before it recorded a prompt.
	unsent bool
}

func reserveWake(
	ctx context.Context, tx *sql.Tx, source actor, swarmState, target, reason string, covered int,
) (int64, error) {
	state := promptPending
	if swarmState == statePaused {
		state = wakeHeld
	}
	// The operator writes the feed post. Swarm writes the pointer delivered to the session.
	origin := invocationWakeOrigin
	if source.role == roleOperator || source.selectedByOperator {
		origin = extensionWakeOrigin
	}
	// A restart blocks the first attempt. The original invocation cannot reserve a sender for recovery.
	var id int64
	err := tx.QueryRowContext(ctx, `INSERT INTO outbox
		(swarm_id, target_name, first_unread_seq, reason, origin, state, idempotency_key, refuse_human_stop, covered_seq)
		SELECT ?, m.name, MIN(f.seq), ?,
			CASE WHEN EXISTS (SELECT 1 FROM member_restarts r WHERE r.swarm_id=m.swarm_id
				AND r.member_name=m.name AND r.state='running') THEN 'extension' ELSE ? END,
			?, 'reserving:' || ? || ':' || m.name, ?, MAX(MIN(f.seq), ?)
		FROM members m JOIN messages f ON f.swarm_id = m.swarm_id AND f.seq > m.read_seq AND f.author_name <> m.name
		WHERE m.swarm_id = ? AND m.name = ? GROUP BY m.name RETURNING id`,
		source.swarmID, reason, origin, state, source.swarmID,
		source.role == roleMember || source.role == roleHelper, covered, source.swarmID, target).Scan(&id)
	if err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE outbox SET idempotency_key =
		'swarm:' || swarm_id || ':wake:' || id || ':' || send_epoch WHERE id = ?`, id); err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, "UPDATE members SET outstanding_wake_id = ? WHERE swarm_id = ? AND name = ?",
		id, source.swarmID, target)
	return id, err
}

const wakeSelect = `SELECT o.id, o.swarm_id, o.target_name, COALESCE(m.session_id, ''),
	o.idempotency_key, o.state, o.attempt, o.first_unread_seq, f.author_name, COALESCE(o.last_error, ''),
	o.refuse_human_stop, m.operator_stopped, m.last_stop_seq, o.origin, m.restarts
	FROM outbox o JOIN members m ON m.swarm_id = o.swarm_id AND m.name = o.target_name
	JOIN messages f ON f.swarm_id = o.swarm_id AND f.seq = o.first_unread_seq`

func (w *wake) scan(scanner interface{ Scan(...any) error }) error {
	return scanner.Scan(
		&w.id,
		&w.swarmID,
		&w.target,
		&w.sessionID,
		&w.key,
		&w.state,
		&w.attempt,
		&w.firstUnread,
		&w.author,
		&w.lastError,
		&w.refuseHumanStop,
		&w.operatorStopped,
		&w.stopSeq,
		&w.origin,
		&w.restarts,
	)
}

func loadWake(ctx context.Context, db *swarmStore, id int64) (wake, error) {
	var w wake
	err := w.scan(db.QueryRowContext(ctx, wakeSelect+" WHERE o.id = ? AND o.reason IN ('mention', 'report')", id))
	return w, err
}

func claimWake(ctx context.Context, db *swarmStore, w *wake) (bool, error) {
	result, err := db.ExecContext(
		ctx,
		`UPDATE outbox SET state = 'sending', attempt = attempt + 1, last_error = NULL, origin = ?
		WHERE id = ? AND state = ? AND attempt = ? AND idempotency_key = ?
		AND EXISTS (SELECT 1 FROM swarms s WHERE s.id = outbox.swarm_id AND s.state = 'open')
		AND EXISTS (SELECT 1 FROM members m WHERE m.swarm_id = outbox.swarm_id AND m.name = outbox.target_name
			AND m.state = 'live' AND m.outstanding_wake_id = outbox.id
			AND NOT EXISTS (SELECT 1 FROM member_restarts r WHERE r.swarm_id = m.swarm_id
				AND r.member_name = m.name AND r.state = 'running'))`,
		w.origin,
		w.id,
		w.state,
		w.attempt,
		w.key,
	)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	if n == 1 {
		w.state = promptSending
		w.attempt++
	}
	return n == 1, err
}

func settleWake(ctx context.Context, db *swarmStore, w wake, result wakeSettlement) (updated bool, err error) {
	err = db.write(ctx, func(tx *sql.Tx) error {
		// Pause marks pause_cancel in SQLite before canceling the queued prompt; a stale
		// background status check must neither consume that cancellation nor erase the fence.
		res, err := tx.ExecContext(ctx, `UPDATE outbox SET state = ?,
			origin = CASE WHEN ? THEN 'extension' ELSE origin END,
			attempt = attempt - ?,
			last_error = CASE WHEN ? = 'admitted' AND ? = '' AND ? = '' AND COALESCE(last_error, '') = ?
				THEN last_error ELSE NULLIF(?, '') END,
			disposition = COALESCE(NULLIF(?, ''), disposition),
			turn_id = COALESCE(NULLIF(?, ''), turn_id),
			queue_entry_id = COALESCE(NULLIF(?, ''), queue_entry_id),
			settled_at = CASE WHEN ? IN ('pending', 'sending') THEN NULL ELSE
				strftime('%Y-%m-%dT%H:%M:%fZ', 'now') END
			WHERE id = ? AND state = ? AND attempt = ? AND idempotency_key = ?
				AND NOT (? = 'consumed' AND ? = 'canceled' AND COALESCE(last_error, '') = ?)`,
			result.state, result.background, result.unsent,
			result.state, result.reason, result.turnID, pauseCancelPending, result.reason,
			result.disposition, result.turnID, result.queueID,
			result.state, w.id, w.state, w.attempt, w.key,
			result.state, result.reason, pauseCancelPending)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		updated = n == 1
		if err != nil || !updated {
			return err
		}
		return applyWakeSettlement(ctx, tx, w, result)
	})
	return updated, err
}

// recordWakeTurn marks that a queued wake started its turn. The host keeps the queue
// entry in the receipt, so the entry alone does not tell a waiting wake from a running one.
func recordWakeTurn(ctx context.Context, db *swarmStore, w wake, turnID string) error {
	_, err := db.ExecContext(ctx, `UPDATE outbox SET turn_id = ?
		WHERE id = ? AND state = 'admitted' AND attempt = ? AND idempotency_key = ?
			AND COALESCE(turn_id, '') = '' AND COALESCE(last_error, '') <> ?`,
		turnID, w.id, w.attempt, w.key, pauseCancelPending)
	if err != nil {
		return fmt.Errorf("swarm %s: record the turn of wake %d: %w", w.swarmID, w.id, err)
	}
	return nil
}

func applyWakeSettlement(ctx context.Context, tx *sql.Tx, w wake, result wakeSettlement) error {
	var err error
	if w.state == promptSending && result.state != promptSending {
		if err := clearUnconfirmedWake(ctx, tx, w); err != nil {
			return err
		}
	}
	switch result.state {
	case promptAdmitted:
		if !w.refuseHumanStop && w.operatorStopped {
			_, err = tx.ExecContext(ctx, `UPDATE members SET operator_stopped = 0
					WHERE swarm_id = ? AND name = ? AND last_stop_seq = ?`, w.swarmID, w.target, w.stopSeq)
		}
		if err == nil {
			err = clearHopLimitNoticeOnRecovery(ctx, tx, w)
		}
	case wakeConsumed, wakeRefused, wakeLost, wakeCanceled:
		_, err = tx.ExecContext(ctx,
			"UPDATE members SET outstanding_wake_id = NULL WHERE swarm_id = ? AND outstanding_wake_id = ?",
			w.swarmID, w.id)
		if err == nil && result.state == wakeConsumed && result.hopRecovered {
			err = clearHopLimitNoticeOnRecovery(ctx, tx, w)
		}
		if err == nil && result.state == wakeRefused {
			err = recordWakeRefusal(ctx, tx, w, result.reason)
		}
		if err == nil && result.state == wakeConsumed && result.reason != "" {
			err = recordUnreadWakeFailure(ctx, tx, w, result.reason)
		}
		if err == nil && result.replayAfter > 0 {
			err = reserveUnreadSuccessor(ctx, tx, w, result.replayAfter)
		}
	}
	return err
}

func clearUnconfirmedWake(ctx context.Context, tx *sql.Tx, w wake) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM provider_notice_events
		WHERE swarm_id = ? AND event_key = 'unconfirmed:' || ? AND batched = 0`, w.swarmID, w.key)
	if err != nil {
		return fmt.Errorf("swarm %s: clear unconfirmed wake %d: %w", w.swarmID, w.id, err)
	}
	return nil
}

func reportUnconfirmedWake(ctx context.Context, db *swarmStore, w wake) error {
	action := "Use compozy__session_prompt in queue mode to ask the member to read the feed."
	if w.target == roleLead {
		action = "Read the feed with ext__swarm__read."
	}
	_, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO provider_notice_events (swarm_id, event_key, message)
		SELECT swarm_id, 'unconfirmed:' || idempotency_key,
			'The host has not confirmed the wake for ' || target_name || ' from feed #' || first_unread_seq || '. ' || ?
		FROM outbox WHERE id = ? AND idempotency_key = ? AND state = 'sending' AND last_error = 'uncertain'
			AND EXISTS (SELECT 1 FROM members WHERE outstanding_wake_id = outbox.id
				AND read_seq < MAX(outbox.first_unread_seq, outbox.covered_seq))`,
		action, w.id, w.key)
	if err != nil {
		return fmt.Errorf("swarm %s: report unconfirmed wake %d for member %s: %w", w.swarmID, w.id, w.target, err)
	}
	return nil
}

func recordUnreadWakeFailure(ctx context.Context, tx *sql.Tx, w wake, reason string) error {
	if w.target == roleLead || w.lastError == readCancelPending || w.lastError == pauseCancelPending {
		return nil
	}
	_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO provider_notice_events (swarm_id, event_key, message)
		SELECT swarm_id, 'wake:' || ?, 'The wake for ' || name || ' ended with status ' || ? || '.'
		FROM members WHERE swarm_id = ? AND name = ? AND state = 'live' AND read_seq < ?`,
		w.id, reason, w.swarmID, w.target, w.firstUnread)
	if err != nil {
		return fmt.Errorf("swarm %s: report unread wake %d for member %s: %w", w.swarmID, w.id, w.target, err)
	}
	return nil
}

func consumeReadWake(ctx context.Context, q feedQuery, a actor, through int) error {
	// A read resolves the notice, but an in-flight admission can still queue a prompt.
	if _, err := q.ExecContext(ctx, `DELETE FROM provider_notice_events WHERE swarm_id = ? AND batched = 0
		AND event_key = (SELECT 'unconfirmed:' || o.idempotency_key FROM members m
			JOIN outbox o ON o.id = m.outstanding_wake_id WHERE m.swarm_id = ? AND m.name = ?
			AND o.state = 'sending' AND MAX(o.first_unread_seq, o.covered_seq) <= ?)`,
		a.swarmID, a.swarmID, a.name, through); err != nil {
		return fmt.Errorf("swarm %s: clear read wake notice for %s: %w", a.swarmID, a.name, err)
	}
	var id int64
	err := q.QueryRowContext(ctx, `UPDATE outbox SET state = 'consumed',
		settled_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE id = (SELECT outstanding_wake_id FROM members WHERE swarm_id = ? AND name = ?)
			AND MAX(first_unread_seq, covered_seq) <= ?
			AND (state IN ('pending','held') OR (state = 'admitted' AND COALESCE(queue_entry_id, '') = ''))
		RETURNING id`, a.swarmID, a.name, through).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = q.ExecContext(ctx, `UPDATE members SET outstanding_wake_id = NULL
		WHERE swarm_id = ? AND name = ? AND outstanding_wake_id = ?`, a.swarmID, a.name, id)
	return err
}

func recoverWakeReservations(ctx context.Context, db *swarmStore) error {
	return db.write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE members SET outstanding_wake_id = NULL
			WHERE outstanding_wake_id IN (SELECT id FROM outbox WHERE state = 'lost')`)
		if err != nil {
			return err
		}
		// An unsent pointer without coverage can predate sender tracking. Only
		// recover it as a system notice if no other session could have sent it.
		_, err = tx.ExecContext(ctx, `UPDATE outbox AS o SET origin = 'extension'
			WHERE o.state = 'pending' AND o.reason = 'mention' AND o.origin = 'invocation'
			AND o.attempt = 0 AND o.send_epoch = 0 AND o.covered_seq = 0 AND o.refuse_human_stop = 0
			AND EXISTS (SELECT 1 FROM messages f WHERE f.swarm_id = o.swarm_id
				AND f.seq = o.first_unread_seq AND f.author_kind = 'system')
			AND NOT EXISTS (SELECT 1 FROM messages f WHERE f.swarm_id = o.swarm_id
				AND f.seq >= o.first_unread_seq AND f.author_name <> o.target_name
				AND f.author_kind NOT IN ('system', 'operator'))`)
		if err != nil {
			return fmt.Errorf("recover unsent system notices: %w", err)
		}
		_, err = tx.ExecContext(ctx, `UPDATE outbox SET last_error = 'uncertain'
			WHERE state = 'sending' AND reason IN ('mention','report')`)
		if err != nil {
			return err
		}
		// A restart already provides a natural batching point for lost reservations.
		_, err = tx.ExecContext(ctx, `UPDATE swarms SET wake_notice_due_ms = 0
			WHERE id IN (SELECT swarm_id FROM outbox WHERE state = 'lost' AND notice_batched = 0
				AND reason IN ('mention','report'))`)
		return err
	})
}

func abandonedWakeIDs(ctx context.Context, db *swarmStore, id string) (ids []int64, err error) {
	rows, err := db.QueryContext(ctx, `SELECT o.id FROM outbox o JOIN swarms s ON s.id = o.swarm_id
		WHERE s.id = ? AND s.state = 'open' AND o.state IN ('pending','held') AND o.reason IN ('mention','report')
		ORDER BY o.id`, id)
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

func wakeOutcomeReason(ctx context.Context, q rowQuery, id int64) (string, error) {
	var state, reason string
	err := q.QueryRowContext(ctx, "SELECT state, COALESCE(last_error, '') FROM outbox WHERE id = ?", id).
		Scan(&state, &reason)
	switch state {
	case wakeRefused, wakeLost, wakeCanceled:
		return firstNonempty(reason, state), err
	case wakeHeld:
		return firstNonempty(reason, statePaused), err
	case promptPending:
		if daemonUnavailable(reason) {
			return reason, err
		}
		return promptPending, err
	case promptSending:
		return wakeUncertain, err
	default:
		return "", err
	}
}

func wakesToCheck(ctx context.Context, db *swarmStore, swarmID, sessionID string) (wakes []wake, err error) {
	rows, err := db.QueryContext(ctx, wakeSelect+` WHERE o.swarm_id = ? AND (? = '' OR m.session_id = ?)
		AND ((o.id = m.outstanding_wake_id AND o.state IN ('admitted','sending'))
			OR (o.reason = 'first_prompt' AND o.state = 'admitted'))`, swarmID, sessionID, sessionID)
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
