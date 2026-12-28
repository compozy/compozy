package swarm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

type restartKey struct{ caller, key string }

// The caller holds controls and lifecycle. Close the cursor before any host call or store write.
func pendingRestarts(
	ctx context.Context,
	db *swarmStore,
	id, name string,
	cascade bool,
) (keys []restartKey, err error) {
	rows, err := db.QueryContext(ctx, `SELECT requested_by, request_id FROM member_restarts
		WHERE swarm_id = ?1 AND (?2 = '' OR member_name = ?2 OR (?3 AND requested_by = ?2))
		AND (state = 'running' OR (state = 'failed' AND (child_archived = 0 OR (?3 AND session_id IS NULL))))
		ORDER BY id`, id, name, cascade)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var k restartKey
		if err := rows.Scan(&k.caller, &k.key); err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	return keys, rows.Err()
}

func suppressRestartDelivery(ctx context.Context, q feedQuery, id, name string, cascade bool) error {
	_, err := q.ExecContext(ctx, `UPDATE member_restarts SET delivery='canceled'
		WHERE swarm_id = ?1 AND (?2 = '' OR member_name = ?2 OR (?3 AND requested_by = ?2))
		AND state='running' AND step >= 3`, id, name, cascade)
	return err
}

// Leave time for the roster even if a host call blocks.
func settleSwarmRestarts(ctx context.Context, c call, id string, finish bool) error {
	budget := c.db.limits().stopTimeout
	if end, ok := ctx.Deadline(); ok {
		budget = min(budget, time.Until(end)/2)
	}
	settle, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	_, err := settleRestart(settle, c, id, "", finish)
	return err
}

// An empty name selects the swarm. Retirement includes the helpers of the target.
func settleRestart(ctx context.Context, c call, id, name string, cascade bool) (accepted bool, err error) {
	// For the entire swarm, recordSwarmPause already saved suppression with the control decision.
	if name != "" {
		if err := suppressRestartDelivery(ctx, c.db, id, name, cascade); err != nil {
			return false, err
		}
	}
	keys, err := pendingRestarts(ctx, c.db, id, name, cascade)
	if err != nil {
		return false, err
	}
	var result error
	for _, k := range keys {
		r, err := loadRestart(ctx, c.db, id, k.caller, k.key)
		if err == nil {
			switch {
			case r.state == restartFailed:
				err = archiveRestartChild(ctx, c, &r)
			case r.step < restartStopping:
				err = cancelRestart(ctx, c, &r)
			default:
				if err = closePreviousSession(ctx, c, &r); err == nil {
					err = deliverRestart(ctx, c, &r, "")
					accepted = accepted || r.MessageSent
				}
			}
		}
		result = errors.Join(result, err)
	}
	return accepted, result
}

func reconcileRestarts(ctx context.Context, c call, id string, now time.Time) error {
	// This read only avoids the locks. The journal under both locks owns the recovery decision.
	var pending bool
	err := c.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM member_restarts WHERE swarm_id = ?
		AND (state = 'running' OR (state = 'failed' AND child_archived = 0)))`, id).Scan(&pending)
	if err != nil || !pending {
		return err
	}
	unlock, err := lockMemberControl(ctx, c, actor{swarmID: id})
	if err != nil {
		return err
	}
	defer unlock()
	var state string
	var epoch int
	if err := c.db.QueryRowContext(ctx, "SELECT state, epoch FROM swarms WHERE id = ?", id).
		Scan(&state, &epoch); err != nil {
		return err
	}
	keys, err := pendingRestarts(ctx, c.db, id, "", false)
	if err != nil {
		return err
	}
	var result error
	for _, k := range keys {
		r, err := loadRestart(ctx, c.db, id, k.caller, k.key)
		if err == nil {
			err = recoverRestart(ctx, c, &r, state, epoch, now)
		}
		result = errors.Join(result, err)
	}
	return result
}

func recoverRestart(ctx context.Context, c call, r *restartIntent, state string, epoch int, now time.Time) error {
	if r.state == restartFailed {
		return archiveRestartChild(ctx, c, r)
	}
	if state != stateOpen && state != statePaused {
		return nil
	}
	if r.step < restartStopping {
		if epoch == r.epoch && now.Before(time.UnixMilli(r.started).Add(restartTimeout)) {
			return nil
		}
		r.background = true
		return cancelRestart(ctx, c, r)
	}
	step := r.step
	if err := closePreviousSession(ctx, c, r); err != nil || state == statePaused && !r.suppressed {
		return err
	}
	r.background = !r.suppressed
	if err := deliverRestart(ctx, c, r, ""); err != nil {
		return err
	}
	slog.WarnContext(
		ctx,
		"swarm member restart finished after an interruption",
		"swarm_id",
		r.swarmID,
		"member",
		r.Name,
		"step",
		step,
	)
	return nil
}

// A create can finish after a complete catalog showed no child. Restore the repair flag before the archive.
func repairLateRestartChild(ctx context.Context, c call, row contracts.AnnotatedSessionSummary) error {
	id := row.Annotation.Key
	unlock, err := lockMemberControl(ctx, c, actor{swarmID: id})
	if err != nil {
		return err
	}
	defer unlock()
	r := restartIntent{swarmID: id, SessionID: row.ID}
	err = c.db.QueryRowContext(ctx, `UPDATE member_restarts SET child_archived=0, session_id=?
		WHERE swarm_id=? AND child_name=? AND state='failed' AND session_id IS NULL AND child_archived=1
		RETURNING id,previous_session_id,member_name`, row.ID, id, row.Annotation.Name).
		Scan(&r.id, &r.PreviousSessionID, &r.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return archiveRestartChild(ctx, c, &r)
}

func restartNotice(ctx context.Context, tx *sql.Tx, r *restartIntent, finished bool) error {
	body := fmt.Sprintf(
		"Swarm canceled the restart of %s, because it was interrupted. %s continues in its present session.",
		r.Name,
		r.Name,
	)
	if finished {
		body = fmt.Sprintf(
			"Swarm finished the restart of %s after an interruption. Its new session has brief #%d.",
			r.Name,
			r.BriefSeq,
		)
	}
	if err := appendSystemMessage(ctx, tx, r.swarmID, body); err != nil {
		return err
	}
	return queueProviderNotice(ctx, tx, r.swarmID, fmt.Sprintf("restart:%d", r.id), body)
}

// First prompts do not participate in the ordinary mention and report batch query.
func restartStopNotice(ctx context.Context, tx *sql.Tx, r *restartIntent) error {
	var w wake
	if err := w.scan(tx.QueryRowContext(ctx, wakeSelect+" WHERE o.idempotency_key = ?", r.promptKey())); err != nil {
		return err
	}
	if err := recordWakeRefusal(ctx, tx, w, wakeRefusalStopped); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO provider_notice_events (swarm_id,event_key,message)
		SELECT swarm_id,'wake:' || id,'Wake to ' || target_name || ': ' || last_error FROM outbox
		WHERE id=? AND notice_batched=0`, w.id)
	return err
}

// A person can start a turn between the stop and the archive, or on an unprompted child.
func archiveRestartSession(ctx context.Context, c call, id string) (string, error) {
	reason, err := archiveMemberSession(ctx, c, id)
	if code, _ := hostError(err); code != "session_archive_requires_stopped" {
		return reason, err
	}
	var reply struct{}
	if err := c.host.Request(ctx, sdk.HostAPIMethodSessionsStop, target(c, id), &reply); err != nil {
		return "", err
	}
	return archiveMemberSession(ctx, c, id)
}
