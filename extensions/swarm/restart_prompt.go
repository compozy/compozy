package swarm

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/compozy/compozy/sdk/go/contracts"
)

func (r *restartIntent) promptKey() string { return "swarm:" + r.swarmID + ":first:" + r.child }

func (r *restartIntent) renderPrompt(ctx context.Context, tx *sql.Tx) (cursor int, err error) {
	rows, err := tx.QueryContext(
		ctx,
		`SELECT f.seq, COUNT(*) OVER () FROM messages f JOIN members m ON m.swarm_id = f.swarm_id
		WHERE m.swarm_id = ? AND m.name = ? AND f.seq>m.read_seq AND f.seq<? AND f.author_name<>m.name
		AND f.kind<>'brief' AND EXISTS(SELECT 1 FROM json_each(f.mentions_json) WHERE value = m.name)
		ORDER BY f.seq LIMIT 16`,
		r.swarmID,
		r.Name,
		r.BriefSeq,
	)
	if err != nil {
		return 0, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	cursor = r.BriefSeq
	var numbers []string
	var total int
	for rows.Next() {
		var seq int
		if err := rows.Scan(&seq, &total); err != nil {
			return 0, err
		}
		if len(numbers) == 0 {
			cursor = seq - 1
		}
		numbers = append(numbers, fmt.Sprintf("#%d", seq))
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[swarm %s] You continue as %s: %s\n", r.swarmID, r.Name, r.input.Assignment)
	fmt.Fprintf(
		&b,
		"You start with a new context. An earlier session of %s worked on this. Its work is in your working copy.\n",
		r.Name,
	)
	if wt := r.Worktree; wt != nil {
		branch := "branch " + wt.Branch
		if wt.Branch == "" {
			branch = "detached HEAD"
		}
		files := "files"
		if wt.ChangedFiles == 1 {
			files = "file"
		}
		fmt.Fprintf(&b, "Your own working copy: %s (%s, %d uncommitted %s).\n", wt.Path, branch, wt.ChangedFiles, files)
	} else {
		fmt.Fprintf(&b, "You share the working copy of @%s. Uncommitted files can belong to other members.\n", r.caller)
	}
	b.WriteString("Inspect the commits and the uncommitted files before you change anything.\n")
	if total > 0 {
		fmt.Fprintf(&b, "Unread messages that mention you: %s", strings.Join(numbers, ", "))
		if total > len(numbers) {
			fmt.Fprintf(&b, " and %d more", total-len(numbers))
		}
		b.WriteString(". Read them with ext__swarm__read.\n")
	}
	fmt.Fprintf(&b, "Brief #%d:\n\n%s", r.BriefSeq, r.input.Brief)
	r.prompt = b.String()
	return cursor, nil
}

func withdrawRestartWakes(ctx context.Context, c call, r *restartIntent) error {
	rows, err := c.db.QueryContext(ctx, wakeSelect+` WHERE o.swarm_id = ? AND o.target_name = ? AND m.session_id = ?
		AND (o.state = 'sending' OR (o.state IN ('admitted', 'consumed') AND COALESCE(o.queue_entry_id, '')<>''
		AND COALESCE(o.turn_id, '') = ''))`, r.swarmID, r.Name, r.PreviousSessionID)
	if err != nil {
		return err
	}
	var pending []wake
	for rows.Next() {
		var w wake
		if err := w.scan(rows); err != nil {
			return errors.Join(err, rows.Close())
		}
		pending = append(pending, w)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for i := range pending {
		if err := withdrawRestartWake(ctx, c, pending[i]); err != nil {
			return err
		}
	}
	return nil
}

func withdrawRestartWake(ctx context.Context, c call, w wake) error {
	current, err := promptStatus(ctx, c, w)
	if isMissingWakeSession(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if current.State == promptStateUnknown && !canRetryWake(current) {
		return errors.New("swarm: wake admission is still in progress")
	}
	if current.State != promptStateQueued || current.TurnID != "" {
		return nil
	}
	if current.QueueEntryID == "" {
		return fmt.Errorf("swarm wake %d is queued without an entry ID", w.id)
	}
	var reply contracts.SessionPromptResult
	err = c.host.Request(ctx, cancelInputMethod, contracts.SessionInputTargetParams{
		WorkspaceID: c.workspace, SessionID: w.sessionID, QueueEntryID: current.QueueEntryID,
	}, &reply)
	if err == nil || isMissingWakeSession(err) {
		return nil
	}
	// The queue can start the turn before cancellation. The stop then owns it.
	after, lookupErr := promptStatus(ctx, c, w)
	if lookupErr == nil && (after.State == turnStateRunning || terminalWakeStatus(after.State)) {
		return nil
	}
	return errors.Join(err, lookupErr)
}

// Only the original call supplies invocation. Settlement checks admission before it cancels an unsent prompt.
func deliverRestart(ctx context.Context, c call, r *restartIntent, invocation string) error {
	if r.step != restartClosed {
		return errors.New("swarm: close the earlier session before prompt admission")
	}
	state, err := messageSwarmState(ctx, c.db, r.swarmID)
	if err != nil {
		return err
	}
	if !r.suppressed && state != stateOpen {
		return invalidState(state)
	}
	key := r.promptKey()
	params := contracts.SessionsPromptParams{
		WorkspaceID: c.workspace, SessionID: r.SessionID, MessageID: key, IdempotencyKey: key,
		InvocationID: invocation, Wait: waitForAdmission, WhenBusy: whenBusyQueue, Message: r.prompt,
		RefuseIfStoppedBy: []string{stopActorHuman, callerSession},
	}
	var retryReservation bool
	if invocation == "" || r.suppressed {
		status, err := promptStatus(ctx, c, wake{sessionID: r.SessionID, key: key})
		switch {
		case isMissingWakeSession(err):
			r.deleted = isSessionNotFound(err)
			if !r.suppressed {
				return completeRestart(ctx, c.db, r, wakeSettlement{state: wakeRefused, reason: stateRetired})
			}
		case err != nil:
			return err
		case status.State != promptStateUnknown:
			return completeRestart(ctx, c.db, r, admissionSettlement(status))
		case !canRetryWake(status):
			return errors.New("swarm: first message admission is still in progress")
		}
		if r.suppressed {
			return completeRestart(ctx, c.db, r, wakeSettlement{state: wakeCanceled, reason: wakeCanceled})
		}
		retryReservation = status.ReservationRetryable
	}
	return sendRestartPrompt(ctx, c, r, params, retryReservation)
}

func sendRestartPrompt(
	ctx context.Context, c call, r *restartIntent, params contracts.SessionsPromptParams, retryReservation bool,
) error {
	var origin string
	err := c.db.QueryRowContext(ctx, `UPDATE outbox SET state = 'sending', attempt = attempt+1,
		origin = CASE WHEN ? THEN 'extension' ELSE origin END WHERE idempotency_key = ? RETURNING origin`,
		params.InvocationID == "" && !retryReservation, params.IdempotencyKey).Scan(&origin)
	if err != nil {
		return err
	}
	params.RequireSenderReservation = retryReservation && origin == invocationWakeOrigin
	result, err := c.host.PromptSession(ctx, params)
	settle, cancel := context.WithTimeout(context.WithoutCancel(ctx), wakeHostTimeout)
	defer cancel()
	if err != nil {
		code, _ := hostError(err)
		rejection, final := rejectedWake(err, code)
		if !final || rejection.state == wakeHeld || code == wakeIdentityConflict {
			return err
		}
		r.deleted = isSessionNotFound(err)
		rejection.state = wakeRefused
		return completeRestart(settle, c.db, r, rejection)
	}
	return completeRestart(settle, c.db, r, wakeSettlement{state: promptAdmitted,
		disposition: string(result.Disposition), turnID: admittedTurnID(result), queueID: result.QueueEntryID})
}

func completeRestart(ctx context.Context, db *swarmStore, r *restartIntent, w wakeSettlement) error {
	r.setDeliveryResult(w)
	delivery := w.state
	if r.MessageSent {
		delivery = "sent"
	}
	result, err := json.Marshal(r.restartResult)
	if err != nil {
		return err
	}
	err = db.write(ctx, func(tx *sql.Tx) error {
		if !r.MessageSent {
			if _, err := tx.ExecContext(ctx, `UPDATE members SET read_seq = MIN(read_seq, brief_seq-1)
		WHERE swarm_id = ? AND name = ? AND session_id = ?`, r.swarmID, r.Name, r.SessionID); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(
			ctx,
			`UPDATE outbox SET state = ?, disposition = ?, turn_id = ?, queue_entry_id = ?, last_error = NULLIF(?, ''),
		settled_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE idempotency_key = ?`,
			w.state,
			w.disposition,
			w.turnID,
			w.queueID,
			w.reason,
			r.promptKey(),
		)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(
			ctx,
			`UPDATE member_restarts SET state = 'done', step = 6, delivery = ?, result_json = ?, prompt_text = NULL
		WHERE id = ? AND state = 'running' AND step = 5`,
			delivery,
			string(result),
			r.id,
		)
		if err != nil {
			return err
		}
		if w.reason == wakeRefusalStopped {
			if err := restartStopNotice(ctx, tx, r); err != nil {
				return err
			}
		}
		if r.background {
			return restartNotice(ctx, tx, r, true)
		}
		return nil
	})
	if err == nil {
		r.step, r.state = 6, restartDone
		slog.InfoContext(
			ctx,
			"swarm member restarted",
			"swarm_id",
			r.swarmID,
			"member",
			r.Name,
			"previous_session_id",
			r.PreviousSessionID,
			"session_id",
			r.SessionID,
			"duration_ms",
			time.Now().UnixMilli()-r.started,
			"interrupted_turn",
			r.input.Interrupted,
		)
	}
	return err
}

func (r *restartIntent) setDeliveryResult(w wakeSettlement) {
	r.Warnings = cleanupWarnings(r.cleanup)
	r.MessageSent = w.state == promptAdmitted

	switch {
	case r.deleted:
		r.Next = fmt.Sprintf("Swarm did not send the first message. The new session of %s was deleted. "+
			"Brief #%d is in the feed. Assign the work to another member or add a member.", r.Name, r.BriefSeq)
	case r.MessageSent:
		r.Next = fmt.Sprintf(
			"Swarm restarted %s with brief #%d. Its earlier session is archived. "+
				"End your turn and wait for its report. Do not poll.",
			r.Name,
			r.BriefSeq,
		)
	default:
		r.Next = fmt.Sprintf(
			"Swarm restarted %s, but did not send its first message: %s. Mention it to start. Its brief #%d is unread.",
			r.Name,
			w.reason,
			r.BriefSeq,
		)
	}
}
