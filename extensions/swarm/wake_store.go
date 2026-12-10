package swarm

import (
	"context"
	"database/sql"
	"errors"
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
	id                            int64
	attempt, firstUnread          int
	swarmID, target, sessionID    string
	key, state, author, lastError string
	refuseHumanStop               bool
	operatorStopped               bool
}

type wakeSettlement struct {
	state, reason                string
	disposition, turnID, queueID string
}

func reserveWake(
	ctx context.Context, tx *sql.Tx, source actor, swarmState, target, reason string,
) (int64, error) {
	state := promptPending
	if swarmState == statePaused {
		state = wakeHeld
	}
	var id int64
	err := tx.QueryRowContext(ctx, `INSERT INTO outbox
		(swarm_id, target_name, first_unread_seq, reason, origin, state, idempotency_key, refuse_human_stop)
		SELECT ?, m.name, MIN(f.seq), ?, 'invocation', ?, 'reserving:' || ? || ':' || m.name, ?
		FROM members m JOIN messages f ON f.swarm_id = m.swarm_id AND f.seq > m.read_seq
		WHERE m.swarm_id = ? AND m.name = ? GROUP BY m.name RETURNING id`,
		source.swarmID, reason, state, source.swarmID, source.role == roleMember || source.role == roleHelper,
		source.swarmID, target).Scan(&id)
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
	o.refuse_human_stop, m.operator_stopped
	FROM outbox o JOIN members m ON m.swarm_id = o.swarm_id AND m.name = o.target_name
	JOIN messages f ON f.swarm_id = o.swarm_id AND f.seq = o.first_unread_seq`

func (w *wake) scan(scanner interface{ Scan(...any) error }) error {
	return scanner.Scan(&w.id, &w.swarmID, &w.target, &w.sessionID, &w.key, &w.state, &w.attempt,
		&w.firstUnread, &w.author, &w.lastError, &w.refuseHumanStop, &w.operatorStopped)
}

func loadWake(ctx context.Context, db *swarmStore, id int64) (wake, error) {
	var w wake
	err := w.scan(db.QueryRowContext(ctx, wakeSelect+" WHERE o.id = ? AND o.reason IN ('mention', 'report')", id))
	return w, err
}

func claimWake(ctx context.Context, db *swarmStore, w *wake) (bool, error) {
	result, err := db.ExecContext(ctx, `UPDATE outbox SET state = 'sending', attempt = attempt + 1, last_error = NULL
		WHERE id = ? AND state = ? AND attempt = ? AND idempotency_key = ?
		AND EXISTS (SELECT 1 FROM swarms s WHERE s.id = outbox.swarm_id AND s.state = 'open')
		AND EXISTS (SELECT 1 FROM members m WHERE m.swarm_id = outbox.swarm_id AND m.name = outbox.target_name
			AND m.state = 'live' AND m.outstanding_wake_id = outbox.id)`, w.id, w.state, w.attempt, w.key)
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
		res, err := tx.ExecContext(ctx, `UPDATE outbox SET state = ?, last_error = NULLIF(?, ''),
			disposition = COALESCE(NULLIF(?, ''), disposition),
			turn_id = COALESCE(NULLIF(?, ''), turn_id),
			queue_entry_id = COALESCE(NULLIF(?, ''), queue_entry_id),
			settled_at = CASE WHEN ? IN ('pending', 'sending') THEN NULL ELSE
				strftime('%Y-%m-%dT%H:%M:%fZ', 'now') END
			WHERE id = ? AND state = ? AND attempt = ? AND idempotency_key = ?`,
			result.state, result.reason, result.disposition, result.turnID, result.queueID,
			result.state, w.id, w.state, w.attempt, w.key)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		updated = n == 1
		if err != nil || !updated {
			return err
		}
		switch result.state {
		case promptAdmitted:
			if !w.refuseHumanStop && w.operatorStopped {
				_, err = tx.ExecContext(ctx, "UPDATE members SET operator_stopped = 0 WHERE swarm_id = ? AND name = ?",
					w.swarmID, w.target)
			}
		case wakeConsumed, wakeRefused, wakeLost, wakeCanceled:
			_, err = tx.ExecContext(ctx,
				"UPDATE members SET outstanding_wake_id = NULL WHERE swarm_id = ? AND outstanding_wake_id = ?",
				w.swarmID, w.id)
		}
		return err
	})
	return updated, err
}

func consumeReadWake(ctx context.Context, q feedQuery, a actor, through int) error {
	var id int64
	err := q.QueryRowContext(ctx, `UPDATE outbox SET state = 'consumed',
		settled_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE id = (SELECT outstanding_wake_id FROM members WHERE swarm_id = ? AND name = ?)
			AND first_unread_seq <= ? AND state IN ('pending','held','sending','admitted')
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
		_, err := tx.ExecContext(ctx, `UPDATE outbox SET state = 'lost', last_error = 'lost',
			settled_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
			WHERE state = 'pending' AND reason IN ('mention','report')`)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE members SET outstanding_wake_id = NULL
			WHERE outstanding_wake_id IN (SELECT id FROM outbox WHERE state = 'lost')`)
		if err != nil {
			return err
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

// The lifecycle gate excludes active dispatch and resume loops. Their invocation
// authority cannot be recreated by the reconciler, so release the reservation and notify.
func settleAbandonedWakes(ctx context.Context, db *swarmStore, id string, nowMS int64) error {
	return db.write(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE outbox SET state = 'lost', last_error = 'lost',
			settled_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
			WHERE swarm_id = ? AND state IN ('pending', 'held') AND reason IN ('mention', 'report')
			AND EXISTS (SELECT 1 FROM swarms WHERE id = outbox.swarm_id AND state = 'open')`, id)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil || count == 0 {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE members SET outstanding_wake_id = NULL
			WHERE swarm_id = ? AND outstanding_wake_id IN
			(SELECT id FROM outbox WHERE swarm_id = ? AND state = 'lost')`, id, id); err != nil {
			return err
		}
		return scheduleWakeNotice(ctx, tx, id, nowMS)
	})
}

func wakeOutcomeReason(ctx context.Context, q rowQuery, id int64) (string, error) {
	var state, reason string
	err := q.QueryRowContext(ctx, "SELECT state, COALESCE(last_error, '') FROM outbox WHERE id = ?", id).
		Scan(&state, &reason)
	switch state {
	case wakeRefused, wakeLost, wakeCanceled:
		return reason, err
	case wakeHeld:
		return statePaused, err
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
