package swarm

import (
	"context"
	"database/sql"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"time"
)

const (
	wakeLimit         = 16
	postBurst         = 20
	postRefill        = 2 * time.Second
	wakeReasonReport  = "report"
	wakeReasonMention = "mention"
)

func recordPost(
	ctx context.Context, tx *sql.Tx, a actor, draft messageDraft, captures []stagedCapture,
	worktree worktreeReport, now time.Time,
) (postReceipt, []int64, error) {
	state, err := messageSwarmState(ctx, tx, a.swarmID)
	if err != nil {
		return postReceipt{}, nil, err
	}
	if state == stateFinished {
		return postReceipt{}, nil, invalidState(state)
	}
	if err := checkMessageAuthor(ctx, tx, a); err != nil {
		return postReceipt{}, nil, err
	}
	if receipt, found, err := lookupPost(ctx, tx, a.swarmID, draft); err != nil || found {
		return receipt, nil, err
	}
	if err := requireReplyTarget(ctx, tx, a.swarmID, draft.replyTo); err != nil {
		return postReceipt{}, nil, err
	}
	if a.role != roleOperator {
		if err := chargePost(ctx, tx, a, now); err != nil {
			return postReceipt{}, nil, err
		}
	}
	roster, err := messageRoster(ctx, tx, a.swarmID)
	if err != nil {
		return postReceipt{}, nil, err
	}
	report := isReport(a, draft.kind)
	refs := parseReferences(draft.body, a, roster, report)
	draft.cites = refs.cites
	draft.mentions = make([]string, 0, len(refs.targets))
	for _, target := range refs.targets {
		draft.mentions = append(draft.mentions, target.name)
	}
	if refs.operator {
		draft.mentions = append(draft.mentions, roleOperator)
	}
	seq, err := appendMessage(ctx, tx, a.swarmID, draft)
	if err != nil {
		return postReceipt{}, nil, err
	}
	if a.role == roleOperator {
		if err := recordReceipts(ctx, tx, a.swarmID, seq, refs.targets); err != nil {
			return postReceipt{}, nil, err
		}
	}
	if err := endQuietPeriod(ctx, tx, a); err != nil {
		return postReceipt{}, nil, err
	}
	if draft.kind == kindDone {
		if err := finishAssignment(ctx, tx, a, seq); err != nil {
			return postReceipt{}, nil, err
		}
	}
	targets, reserved, err := reserveMessageWakes(ctx, tx, a, state, refs.targets, report, seq)
	if err != nil {
		return postReceipt{}, nil, err
	}
	receipt := postReceipt{
		Seq: seq, Targets: targets, Warnings: refs.warnings, Worktree: worktree, ReportedBy: a.reportedBy(),
	}
	encoded, err := jsonv2.Marshal(receipt)
	if err != nil {
		return postReceipt{}, nil, err
	}
	_, err = tx.ExecContext(ctx, "UPDATE messages SET post_receipt = ? WHERE swarm_id = ? AND seq = ?",
		string(encoded), a.swarmID, seq)
	if err != nil {
		return postReceipt{}, nil, err
	}
	if err := storeCaptures(ctx, tx, a, seq, captures); err != nil {
		return postReceipt{}, nil, err
	}
	receipt.created = true
	return receipt, reserved, nil
}

// endQuietPeriod resets the stall timer. A post from anybody but the lead is progress,
// also without a new turn.
func endQuietPeriod(ctx context.Context, tx *sql.Tx, a actor) error {
	if a.role == roleLead {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE swarms SET quiet_since_ms = NULL, last_stall_notice_at = NULL,
		stalled_since = NULL WHERE id = ?`, a.swarmID); err != nil {
		return fmt.Errorf("swarm %s: reset the stall timer: %w", a.swarmID, err)
	}
	// Keep the event, because it identifies the last reminder. Do not deliver it after this post.
	if _, err := tx.ExecContext(ctx, `UPDATE provider_notice_events SET batched = 1
		WHERE swarm_id = ? AND batched = 0 AND event_key GLOB 'stall:*'`, a.swarmID); err != nil {
		return fmt.Errorf("swarm %s: retire the stall reminder: %w", a.swarmID, err)
	}
	return nil
}

func messageSwarmState(ctx context.Context, q rowQuery, id string) (string, error) {
	var state string
	err := q.QueryRowContext(ctx, "SELECT state FROM swarms WHERE id = ? AND state <> ?", id, stateStarting).
		Scan(&state)
	if errors.Is(err, sql.ErrNoRows) {
		return "", swarmNotFound()
	}
	return state, err
}

func checkMessageAuthor(ctx context.Context, tx *sql.Tx, a actor) error {
	if a.role == roleOperator {
		return nil
	}
	err := tx.QueryRowContext(ctx, "SELECT state FROM members WHERE swarm_id = ? AND name = ?", a.swarmID, a.name).
		Scan(&a.memberState)
	if err != nil {
		return err
	}
	return authorizeMessage(a, kindNote)
}

func lookupPost(ctx context.Context, q rowQuery, swarmID string, draft messageDraft) (postReceipt, bool, error) {
	var encoded string
	err := q.QueryRowContext(ctx, `SELECT post_receipt FROM messages
		WHERE swarm_id = ? AND author_name = ? AND request_id = ? AND post_receipt IS NOT NULL`,
		swarmID, draft.author, draft.requestID).Scan(&encoded)
	if errors.Is(err, sql.ErrNoRows) {
		return postReceipt{}, false, nil
	}
	if err != nil {
		return postReceipt{}, false, err
	}
	var receipt postReceipt
	err = jsonv2.Unmarshal([]byte(encoded), &receipt)
	return receipt, err == nil, err
}

func chargePost(ctx context.Context, tx *sql.Tx, a actor, now time.Time) error {
	var available, updated int64
	cost, at := postRefill.Milliseconds(), now.UnixMilli()
	err := tx.QueryRowContext(ctx,
		"SELECT available_ms, updated_ms FROM post_rates WHERE swarm_id = ? AND author_name = ?",
		a.swarmID, a.name).Scan(&available, &updated)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		available, updated = postBurst*cost, at
	case err != nil:
		return err
	default:
		at = max(at, updated)
		available = min(postBurst*cost, available+at-updated)
	}
	if available < cost {
		return failure(
			"rate_limited",
			"Post rate limit reached.",
			details{"retry_after_ms": cost - available + at - now.UnixMilli()},
		)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO post_rates (swarm_id, author_name, available_ms, updated_ms)
		VALUES (?, ?, ?, ?) ON CONFLICT (swarm_id, author_name)
		DO UPDATE SET available_ms = excluded.available_ms, updated_ms = excluded.updated_ms`,
		a.swarmID, a.name, available-cost, at)
	return err
}

func finishAssignment(ctx context.Context, tx *sql.Tx, a actor, seq int) error {
	_, err := tx.ExecContext(ctx, `UPDATE members SET assignment_state = 'finished', done_summary_seq = ?
		WHERE swarm_id = ? AND name = ?`, seq, a.swarmID, a.name)
	return err
}

func messageRoster(ctx context.Context, tx *sql.Tx, id string) (roster []wakeTarget, err error) {
	rows, err := tx.QueryContext(ctx, `SELECT m.name, m.state, COALESCE(m.session_id, ''), m.group_name,
		COALESCE(o.id, 0), COALESCE(o.state, '')
		FROM members m LEFT JOIN outbox o ON o.id = m.outstanding_wake_id
		WHERE m.swarm_id = ? ORDER BY m.rowid`, id)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var m wakeTarget
		if err := rows.Scan(
			&m.name,
			&m.state,
			&m.sessionID,
			&m.group,
			&m.outstanding,
			&m.outstandingState,
		); err != nil {
			return nil, err
		}
		roster = append(roster, m)
	}
	return roster, rows.Err()
}

func reserveMessageWakes(
	ctx context.Context, tx *sql.Tx, a actor, swarmState string, targets []wakeTarget, report bool, seq int,
) ([]postTarget, []int64, error) {
	var reserved []int64
	results := make([]postTarget, 0, len(targets))
	privileged := a.role == roleLead || a.role == roleOperator
	for _, target := range targets {
		item := postTarget{Name: target.name}
		switch {
		case target.state != stateLive || target.sessionID == "":
			item.Reason = stateRetired
		case target.outstanding != 0:
			if _, err := tx.ExecContext(ctx, `UPDATE outbox SET covered_seq = MAX(covered_seq, ?)
				WHERE id = ? AND reason IN ('mention', 'report')`, seq, target.outstanding); err != nil {
				return nil, nil, err
			}
			if target.outstandingState == wakeHeld {
				item.Reason = statePaused
			} else {
				item.WakeID = target.outstanding
			}
		case !privileged && len(reserved) == wakeLimit:
			item.Reason = "wake_limit"
		default:
			reason := wakeReasonMention
			if report && target.name == roleLead {
				reason = wakeReasonReport
			}
			wakeID, err := reserveWake(ctx, tx, a, swarmState, target.name, reason, seq)
			if err != nil {
				return nil, nil, err
			}
			reserved = append(reserved, wakeID)
			if swarmState == statePaused {
				item.Reason = statePaused
			} else {
				item.WakeID = wakeID
			}
		}
		if privileged && item.Reason != stateRetired && item.Reason != "wake_limit" && target.name != roleLead {
			if _, err := tx.ExecContext(ctx, `UPDATE members SET assignment_state = 'open'
				WHERE swarm_id = ? AND name = ?`, a.swarmID, target.name); err != nil {
				return nil, nil, err
			}
		}
		results = append(results, item)
	}
	if swarmState == statePaused {
		reserved = nil
	}
	return results, reserved, nil
}

func readPostOutcome(ctx context.Context, db *swarmStore, receipt postReceipt) (postResult, error) {
	result := postResult{Seq: receipt.Seq, Woken: []string{}, NotWoken: []wakeOutcome{}, Warnings: receipt.Warnings}
	var lost, pending, deferred bool
	for _, item := range receipt.Targets {
		if item.WakeID != 0 {
			reason, err := wakeOutcomeReason(ctx, db, item.WakeID)
			if err != nil {
				return postResult{}, err
			}
			item.Reason = reason
		}
		if item.Reason == "" {
			result.Woken = append(result.Woken, item.Name)
		} else {
			result.NotWoken = append(result.NotWoken, item.wakeOutcome)
			lost = lost || item.Reason == wakeLost
			pending = pending || item.Reason == promptPending || item.Reason == wakeUncertain
			deferred = deferred || daemonUnavailable(item.Reason)
		}
	}
	if len(result.NotWoken) > 0 {
		warning := fmt.Sprintf(
			"Feed message #%d is saved. The not_woken list describes notifications only.",
			receipt.Seq,
		)
		if lost {
			warning += " Delivery of a lost wake is unknown."
		}
		if pending {
			warning += " Pending or uncertain wakes may still arrive."
		}
		if deferred {
			warning += " The daemon does not accept work yet. Swarm sends these wakes when it does. Do not post again."
		}
		result.Warnings = append(result.Warnings, warning)
	}
	return result, nil
}
