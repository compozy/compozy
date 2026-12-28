package swarm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

type restartKey struct {
	caller, key, unknownChild string
	archived                  bool
}

// One snapshot per settlement. A later pass can still discover a child created after this snapshot.
type restartChildren struct {
	byName map[string]string
	err    error
}

func listRestartChildren(ctx context.Context, c call, id string) restartChildren {
	catalog, err := annotatedSessions(ctx, c, id)
	children := restartChildren{byName: make(map[string]string), err: err}
	for session := range catalog {
		row := catalog[session]
		if row.CreatedByExtension && row.Annotation.Kind == roleMember && row.Annotation.Key == id {
			children.byName[row.Annotation.Name] = row.ID
		}
	}
	return children
}

// The caller holds controls and lifecycle. Close the cursor before any host call or store write.
func pendingRestarts(
	ctx context.Context,
	db *swarmStore,
	id, name string,
	cascade bool,
) (keys []restartKey, err error) {
	rows, err := db.QueryContext(ctx, `SELECT requested_by, request_id,
		CASE WHEN session_id IS NULL THEN child_name ELSE '' END, child_archived FROM member_restarts
		WHERE swarm_id = ?1 AND (?2 = '' OR member_name = ?2 OR (?3 AND requested_by = ?2))
		AND (state = 'running' OR (state = 'failed' AND (child_archived = 0 OR (?3 AND session_id IS NULL))))
		ORDER BY id`, id, name, cascade)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	for rows.Next() {
		var k restartKey
		if err := rows.Scan(&k.caller, &k.key, &k.unknownChild, &k.archived); err != nil {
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

// Each phase leaves at least half of the remaining time for the next phase.
func controlPhase(ctx context.Context, limit time.Duration) (context.Context, context.CancelFunc) {
	if end, ok := ctx.Deadline(); ok {
		limit = min(limit, time.Until(end)/2)
	}
	return context.WithTimeout(ctx, limit)
}

func settleSwarmRestarts(ctx context.Context, c call, id string, finish bool) error {
	settle, cancel := controlPhase(ctx, c.db.limits().stopTimeout)
	defer cancel()
	_, err := settleRestart(settle, c, id, "", finish)
	return err
}

// After a settle error, the known sessions of the restart still get a stop request.
func settleMemberRestart(ctx context.Context, c call, a actor, name string) (accepted bool, err error) {
	settle, cancel := controlPhase(ctx, c.db.limits().stopTimeout)
	defer cancel()
	accepted, settleErr := settleRestart(settle, c, a.swarmID, name, false)
	if settleErr == nil {
		return accepted, nil
	}
	targets, err := includeRestartSessions(ctx, c.db, a.swarmID, nil)
	targets = slices.DeleteFunc(targets, func(m lifecycleMember) bool { return m.name != name })
	stopped, stopErr := stopCatalogMembers(ctx, c, stopResult{}, targets, nil)
	return accepted, errors.Join(settleErr, err, stopErr, recordStopCaller(ctx, c.db, a, stopped.targets...))
}

// Replace the roster entry of each running restart with both known sessions. Neither can advance retirement.
// A canceled restart keeps its roster entry and adds the new session that still needs an archive.
func includeRestartSessions(
	ctx context.Context, db *swarmStore, id string, members []lifecycleMember,
) (targets []lifecycleMember, err error) {
	rows, err := db.QueryContext(ctx, `SELECT member_name, state = 'running',
		CASE WHEN state = 'running' THEN previous_session_id ELSE '' END, COALESCE(session_id,''),
		COALESCE((SELECT m.activity FROM members m WHERE m.swarm_id = member_restarts.swarm_id
			AND m.name = member_restarts.member_name), '')
		FROM member_restarts WHERE swarm_id = ? AND (state = 'running' OR (state = 'failed' AND child_archived = 0))
		ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	running := make(map[string]bool)
	seen := make(map[string]bool)
	for rows.Next() {
		var name, previous, next, activity string
		var unfinished bool
		if err := rows.Scan(&name, &unfinished, &previous, &next, &activity); err != nil {
			return nil, err
		}
		running[name] = running[name] || unfinished
		for _, session := range []string{previous, next} {
			if session != "" && !seen[session] {
				seen[session] = true
				targets = append(targets, lifecycleMember{
					name: name, sessionID: session, activity: activity, unsettled: true,
				})
			}
		}
	}
	members = slices.DeleteFunc(members, func(m lifecycleMember) bool { return running[m.name] || seen[m.sessionID] })
	return append(members, targets...), rows.Err()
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
	var children restartChildren
	if slices.ContainsFunc(keys, func(k restartKey) bool { return k.unknownChild != "" }) {
		lookup, cancel := controlPhase(ctx, c.db.limits().stopTimeout)
		children = listRestartChildren(lookup, c, id)
		cancel()
		// A refused creation with no matching child needs no journal write or share of the budget.
		keys = slices.DeleteFunc(keys, func(k restartKey) bool {
			return k.archived && k.unknownChild != "" && children.byName[k.unknownChild] == ""
		})
	}
	result := children.err
	for i, k := range keys {
		sent, err := settleOneRestart(ctx, c, id, k, children, len(keys)-i)
		accepted = accepted || sent
		result = errors.Join(result, err)
	}
	return accepted, result
}

func settleOneRestart(
	ctx context.Context, c call, id string, k restartKey, children restartChildren, remaining int,
) (bool, error) {
	if end, ok := ctx.Deadline(); ok && remaining > 1 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Until(end)/time.Duration(remaining))
		defer cancel()
	}
	r, err := loadRestart(ctx, c.db, id, k.caller, k.key)
	if err != nil {
		return false, err
	}
	switch {
	case r.state == restartFailed:
		return false, archiveRestartChild(ctx, c, &r, children)
	case r.step < restartStopping:
		return false, cancelRestart(ctx, c, &r, children)
	}
	if err := closePreviousSession(ctx, c, &r); err != nil {
		return false, err
	}
	err = deliverRestart(ctx, c, &r, "")
	return r.MessageSent, err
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
		return archiveRestartChild(ctx, c, r, restartChildren{})
	}
	if state != stateOpen && state != statePaused {
		return nil
	}
	if r.step < restartStopping {
		if epoch == r.epoch && now.Before(time.UnixMilli(r.started).Add(restartTimeout)) {
			return nil
		}
		r.background = true
		return cancelRestart(ctx, c, r, restartChildren{})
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
	return archiveRestartChild(ctx, c, &r, restartChildren{})
}

func restartNotice(ctx context.Context, tx *sql.Tx, r *restartIntent, finished bool) error {
	body := fmt.Sprintf(
		"Swarm canceled the restart of %s, because it was interrupted. %s continues in its present session.",
		r.Name,
		r.Name,
	)
	if finished && !r.MessageSent {
		body = r.Next
	} else if finished {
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
