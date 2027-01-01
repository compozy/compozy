package swarm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

type swarmCheck struct {
	id, lead, state string
	expectedKey     *string
	summary         *string
	createdAt       time.Time
	members         []memberCheck
	epoch           int
	stale           bool
}

type memberCheck struct {
	name, kind, state, sessionID, addedBy, parentSession, requestID string
	stopSeq, addStarted                                             int64
}

const externalRetirementReason = "session_archived_or_deleted"

func (p *provider) reconcileWorkspace(
	ctx context.Context, workspace string, host sessionHost, now time.Time, frames ...*sdk.SessionChangedNotification,
) error {
	_, _, err := p.reconcileWorkspaceWithCatalog(ctx, workspace, host, now, frames...)
	return err
}

func (p *provider) reconcileWorkspaceWithCatalog(
	ctx context.Context, workspace string, host sessionHost, now time.Time, frames ...*sdk.SessionChangedNotification,
) (map[string]contracts.AnnotatedSessionSummary, bool, error) {
	db, err := p.stores.open(ctx, workspace)
	if err != nil || db.readOnly {
		return nil, false, err
	}
	c := call{
		db:        db,
		host:      pacedHost{sessionHost: host, budget: &db.hostBudget, background: true},
		workspace: workspace,
	}
	id := ""
	if len(frames) > 0 && frames[0] != nil && frames[0].Annotation.Namespace == Name {
		id = frames[0].Annotation.Key
	}
	var result error
	swarms, err := loadSwarmChecks(ctx, db, id)
	if err != nil {
		return nil, false, errors.Join(result, err)
	}
	catalog, err := annotatedSessions(ctx, c, id)
	if err != nil {
		return nil, false, errors.Join(result, err)
	}
	for _, frame := range frames {
		observePushedStop(catalog, frame)
	}
	for _, s := range swarms {
		result = errors.Join(result, repairPreviousTurns(ctx, c, s.id))
		result = errors.Join(result, p.reconcileSwarm(ctx, c, s, catalog, now))
		if ctx.Err() != nil {
			return nil, false, errors.Join(result, ctx.Err())
		}
	}
	if id == "" {
		result = errors.Join(result, replayOrphanCheckouts(ctx, c, catalog))
	}
	result = errors.Join(result, p.repairOrphans(ctx, c, catalog))
	if id == "" {
		historyCtx, cancel := context.WithTimeout(ctx, db.limits().historyTimeout)
		defer cancel()
		result = errors.Join(
			result,
			sweepFinishedSwarms(historyCtx, db, now),
			backfillFinishedUsage(historyCtx, c, now),
		)
		readOlderSwarmTurns(ctx, c, swarms)
	}
	if id != "" {
		return catalog, false, result
	}
	quiescent := false
	if result == nil {
		active, activeErr := workspaceHasActiveWork(ctx, db, now)
		quiescent = activeErr == nil && !active
	}
	return catalog, quiescent, result
}

func workspaceHasActiveWork(ctx context.Context, db *swarmStore, now time.Time) (bool, error) {
	var active bool
	err := db.QueryRowContext(ctx, `SELECT
		EXISTS (SELECT 1 FROM swarms WHERE state <> 'finished')
		OR EXISTS (SELECT 1 FROM members WHERE worktree_kept_reason IS NOT NULL)
		OR EXISTS (SELECT 1 FROM orphan_checkout_cleanup WHERE disposition = '')
		OR EXISTS (SELECT 1 FROM member_restarts WHERE `+pendingRestartRepair+`)
		OR EXISTS (SELECT 1 FROM capture_asset_deletes)`).Scan(&active)
	if err != nil || active {
		return active, err
	}
	due, err := dueFinishedUsage(ctx, db, now)
	return len(due) > 0, err
}

func observePushedStop(catalog map[string]contracts.AnnotatedSessionSummary, frame *sdk.SessionChangedNotification) {
	if frame == nil || !explicitStop(frame.StoppedBy) {
		return
	}
	row, ok := catalog[frame.SessionID]
	// The lead facts can change between the frame and the catalog. They do not change the owner of the stop.
	if ok && row.Annotation.Namespace == frame.Annotation.Namespace && row.Annotation.Key == frame.Annotation.Key &&
		row.Annotation.Kind == frame.Annotation.Kind && row.Annotation.Name == frame.Annotation.Name &&
		row.StopSeq >= frame.StopSeq {
		row.StoppedBy = frame.StoppedBy
		catalog[row.ID] = row
	}
}

func (p *provider) reconcileSwarm(
	ctx context.Context, c call, s swarmCheck, catalog map[string]contracts.AnnotatedSessionSummary, now time.Time,
) error {
	if s.state == stateStarting {
		return p.recoverStart(ctx, c, s, catalog[s.lead], now)
	}
	if s.state == stateFinished {
		return errors.Join(reconcileRestarts(ctx, c, s.id, now), reconcileKeptWorktrees(ctx, c, s.id, catalog))
	}
	usage, usageErr := readSwarmUsage(ctx, c, s.id)
	lead := catalog[s.lead]
	stateErr := reconcileSwarmState(ctx, c, &s, lead, usage, usageErr)
	if s.stale || s.state == stateFinished {
		return stateErr
	}
	if stateErr != nil {
		if s.state == statePaused {
			return errors.Join(stateErr, takeBackQueuedWakes(ctx, c, s.id))
		}
		return stateErr
	}
	if s.summary != nil {
		_, err := finishSwarm(ctx, c, s.id, finishInput{Summary: *s.summary})
		return err
	}
	fenceErr := reconcileRestarts(ctx, c, s.id, now)
	if s.state == statePaused {
		fenceErr = errors.Join(fenceErr, takeBackQueuedWakes(ctx, c, s.id))
	}
	if !isSwarmLead(s.id, lead.Annotation) {
		return fenceErr
	}
	return errors.Join(fenceErr, p.reconcileOpenRoster(ctx, c, s, catalog, now))
}

func reconcileSwarmState(
	ctx context.Context, c call, s *swarmCheck, lead contracts.AnnotatedSessionSummary,
	usage usageCheck, usageErr error,
) error {
	unlock, err := c.db.lockLifecycle(ctx, s.id)
	if err != nil {
		return err
	}
	defer unlock()
	var limit *int64
	var epoch int
	if err := c.db.QueryRowContext(ctx, `SELECT state, final_summary, limit_spend_tokens, epoch
		FROM swarms WHERE id = ?`, s.id).Scan(&s.state, &s.summary, &limit, &epoch); err != nil {
		return err
	}
	if epoch != s.epoch {
		s.stale = true
		return nil
	}
	if s.state == stateFinished || s.summary != nil {
		return nil
	}
	if err := reconcileLead(ctx, c.db, s, lead); err != nil {
		return err
	}
	newer, err := storedUsageIsNewer(ctx, c.db, s.id, usage)
	if err != nil || newer {
		return err
	}
	if err := storeUsageSample(ctx, c.db, s.id, usage, usageErr, false); err != nil {
		return errors.Join(usageErr, err)
	}
	if s.state == stateOpen && limit != nil {
		if usageErr != nil {
			if err := noteIncompleteSpend(ctx, c.db, s.id); err != nil {
				return errors.Join(usageErr, err)
			}
		} else {
			paused, err := evaluateSpendLimit(ctx, c.db, s.id, *limit, usage)
			if err != nil {
				return err
			}
			if paused {
				s.state = statePaused
			}
		}
	}
	return nil
}

func isSwarmLead(id string, annotation contracts.SessionAnnotationPayload) bool {
	return annotation.Namespace == Name && annotation.Key == id && annotation.Kind == roleLead
}

func reconcileLead(ctx context.Context, db *swarmStore, s *swarmCheck, lead contracts.AnnotatedSessionSummary) error {
	// A scoped catalog cannot distinguish a moved lead from a missing one. Preserve the
	// roster until the operator can recover the lead or deliberately finish the swarm.
	var cause string
	switch {
	case lead.Archived:
		cause = leadArchivedCause
	case s.state == stateOpen && !isSwarmLead(s.id, lead.Annotation):
		cause = leadUnavailableCause
	case s.state == stateOpen && explicitStop(lead.StoppedBy) && lead.StopSeq > leadStopSequence(*s):
		cause = pauseOperatorStopped
	default:
		return nil
	}
	if err := recordSwarmPause(ctx, db, s.id, cause, nil); err != nil {
		return err
	}
	s.state = statePaused
	return nil
}

func leadStopSequence(s swarmCheck) int64 {
	for _, m := range s.members {
		if m.kind == roleLead {
			return m.stopSeq
		}
	}
	return 0
}

func (p *provider) reconcileOpenRoster(
	ctx context.Context, c call, s swarmCheck, catalog map[string]contracts.AnnotatedSessionSummary, now time.Time,
) error {
	byName := make(map[string]contracts.AnnotatedSessionSummary)
	for _, row := range catalog {
		if row.Annotation.Key == s.id && row.Annotation.Kind == roleMember && row.CreatedByExtension {
			byName[row.Annotation.Name] = row
		}
	}
	var result error
	for _, m := range s.members {
		if m.state == stateRetired || m.state == stateAddFailed {
			continue
		}
		row := catalog[m.sessionID]
		if row.Annotation.Key != s.id {
			row = contracts.AnnotatedSessionSummary{}
		}
		if m.state == stateAdding {
			result = errors.Join(result, p.recoverAdd(ctx, c, s, m, byName[m.name], catalog[m.parentSession], now))
			continue
		}
		result = errors.Join(result, reconcileCurrentMember(ctx, c, s.id, m, row))
	}
	wakeErr := errors.Join(recoverAbandonedWakes(ctx, c, s.id, catalog), refreshWakeStatuses(ctx, c, s.id, ""))
	lead := catalog[s.lead]
	wakeErr = errors.Join(wakeErr, reportSilentMembers(ctx, c.db, s.id, now))
	if result == nil && wakeErr == nil {
		result = recoverAgyPlan(ctx, c, s, lead, now)
	}
	return errors.Join(result, wakeErr, reconcileNotices(ctx, c, s.id, now, !lead.Later))
}

func reconcileMember(
	ctx context.Context, c call, id string, m memberCheck, row contracts.AnnotatedSessionSummary,
) error {
	if m.state == stateRetiring {
		current, err := readLifecycleMember(ctx, c.db, id, m.name)
		if err != nil || current.state == stateRetired {
			return err
		}
		_, err = retireMember(ctx, c, id, current, "")
		return err
	}
	if row.ID == "" {
		return retireMissingMember(ctx, c, id, m)
	}
	if row.Archived {
		return errors.Join(catchUpTurnSpans(ctx, c, id, m, row.Turn), retireMissingMember(ctx, c, id, m))
	}
	// Preserve the current snapshot even when event history cannot be reached.
	return errors.Join(
		saveMemberSnapshot(ctx, c.db, id, m.name, row),
		catchUpTurnSpans(ctx, c, id, m, row.Turn),
		saveTurnRuntime(ctx, c.db, id, m, row),
	)
}

func reconcileKeptWorktrees(
	ctx context.Context, c call, id string, catalog map[string]contracts.AnnotatedSessionSummary,
) error {
	r, err := readStatus(ctx, c.db, id)
	if err != nil {
		return err
	}
	var result error
	for _, wt := range r.KeptWorktrees {
		// A deleted session loses the ownership receipt needed for this read.
		if !catalog[wt.sessionID].Archived || wt.worktreeID == "" {
			continue
		}
		var facts contracts.WorktreesGetResult
		err := c.host.Request(ctx, sdk.HostAPIMethodWorktreesGet, contracts.WorktreesGetParams{
			WorkspaceID: c.workspace, WorktreeID: wt.worktreeID,
		}, &facts)
		if code, _ := hostError(err); code == codeWorktreeNotFound {
			_, err = c.db.ExecContext(ctx, `UPDATE members SET worktree_id = NULL, worktree_kept_reason = NULL,
				retire_step = ? WHERE swarm_id = ? AND name = ? AND worktree_id = ?`, retireRemoved, id, wt.Name, wt.worktreeID)
		}
		if err != nil {
			result = errors.Join(result, fmt.Errorf("reconcile retained Swarm worktree %s: %w", wt.worktreeID, err))
		}
	}
	return result
}

func saveMemberSnapshot(
	ctx context.Context, db *swarmStore, id, name string, row contracts.AnnotatedSessionSummary,
) error {
	return db.write(ctx, func(tx *sql.Tx) error {
		var previous, previousError, kind string
		var seenStop int64
		err := tx.QueryRowContext(ctx, `SELECT activity, COALESCE(last_provider_error, ''), kind, last_stop_seq
			FROM members WHERE swarm_id = ? AND name = ? AND state = 'live' AND session_id=?`, id, name, row.ID).
			Scan(&previous, &previousError, &kind, &seenStop)
		if errors.Is(err, sql.ErrNoRows) || row.StopSeq < seenStop {
			return nil
		}
		if err != nil {
			return err
		}
		if err := writeMemberSnapshot(ctx, tx, id, name, row); err != nil {
			return err
		}
		if kind == roleLead {
			return nil
		}
		if err := publishCurrentRateLimit(ctx, tx, id, name); err != nil {
			return err
		}
		if !memberInterrupted(row, previous, previousError, seenStop) {
			return nil
		}
		body := fmt.Sprintf("%s is %s.", name, row.Activity)
		switch {
		case explicitStop(row.StoppedBy) && row.StopSeq > seenStop:
			body = name + " was stopped by the operator."
			if row.StoppedBy == callerSession {
				body = name + " was stopped by a session."
			}
		case row.Activity == activityFailed && strings.HasPrefix(row.LastProviderError, "restart_refused:"):
			body = name + " could not resume after restart. Reason: " + strings.TrimPrefix(
				row.LastProviderError,
				"restart_refused:",
			) + "."
		case row.Activity == activityStopped:
			body += " Its session and working copy remain. Mention it with the next step to start a new turn."
		}
		return reportProviderError(ctx, tx, id, body)
	})
}

func memberInterrupted(row contracts.AnnotatedSessionSummary, previous, previousError string, seenStop int64) bool {
	switch {
	case row.StopSeq > seenStop && explicitStop(row.StoppedBy):
		// The previous stop can first reach us while the next termination is in progress.
		return true
	case row.State == stateStopping:
		return false
	case row.Activity == activityFailed:
		return previous != activityFailed || previousError != row.LastProviderError
	case row.Activity == activityStopped && row.StoppedBy != "extension:"+Name && row.StoppedBy != callerDaemon:
		// Activity can change while a daemon restores the same stopped session.
		return row.StopSeq > seenStop || (row.StopSeq == 0 && previous != activityStopped)
	default:
		return false
	}
}

func writeMemberSnapshot(
	ctx context.Context, tx *sql.Tx, id, name string, row contracts.AnnotatedSessionSummary,
) error {
	// Releasing an idle runtime advances the sequence while the session is still active.
	completed := row.State == activityStopped
	_, err := tx.ExecContext(
		ctx,
		`UPDATE members SET activity = ?, pending_questions = ?, pending_approvals = ?, pending_credentials = ?,
		last_provider_error = NULLIF(?, ''), operator_stopped = operator_stopped OR (? > last_stop_seq AND ?),
		attention_seen = ?, attention_acknowledged = ?,
		last_stop_seq = ?, latest_turn_id = NULLIF(?, ''),
		stopped_by = CASE WHEN ? AND ? > pending_stop_after THEN pending_stop_role
			WHEN ? OR ? > last_stop_seq THEN NULL ELSE stopped_by END,
		pending_stop_role = CASE WHEN ? AND ? > pending_stop_after THEN NULL ELSE pending_stop_role END,
		pending_stop_after = CASE WHEN ? AND ? > pending_stop_after THEN NULL ELSE pending_stop_after END
		WHERE swarm_id = ? AND name = ? AND session_id = ?`,
		activity(row),
		row.Pending.Questions,
		row.Pending.Approvals,
		row.Pending.Credentials,
		row.LastProviderError,
		row.StopSeq,
		explicitStop(row.StoppedBy),
		row.AttentionSeen,
		row.AttentionAcknowledged,
		row.StopSeq,
		sessionTurnID(row),
		completed && row.StoppedBy == "extension:"+Name, row.StopSeq,
		row.Activity == activityWorking, row.StopSeq,
		completed, row.StopSeq, completed, row.StopSeq,
		id, name, row.ID,
	)
	return err
}

func sessionTurnID(row contracts.AnnotatedSessionSummary) string {
	if row.Turn == nil {
		return ""
	}
	return row.Turn.ID
}

func (p *provider) repairOrphans(
	ctx context.Context, c call, catalog map[string]contracts.AnnotatedSessionSummary,
) error {
	var result error
	for _, row := range catalog {
		switch row.Annotation.Kind {
		case roleLead:
			result = errors.Join(result, p.clearOrphanLead(ctx, c, row))
		case roleMember:
			if row.CreatedByExtension {
				result = errors.Join(result, retireOrphan(ctx, c, row, catalog[row.ParentSessionID]))
			}
		}
	}
	return result
}

func (p *provider) clearOrphanLead(ctx context.Context, c call, row contracts.AnnotatedSessionSummary) error {
	unlock, locked := p.intents.tryLock("start\x00" + c.workspace + "\x00" + row.ID)
	if !locked {
		return nil
	}
	defer unlock()
	var exists bool
	err := c.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM swarms WHERE id = ? AND lead_session_id = ?)",
		row.Annotation.Key, row.ID).Scan(&exists)
	if err != nil || exists {
		return err
	}
	_, err = c.host.AnnotateSession(ctx, contracts.SessionsAnnotateParams{
		WorkspaceID: c.workspace, SessionID: row.ID, Clear: true, ExpectKey: &row.Annotation.Key,
	})
	if isMissingWakeSession(err) {
		return nil
	}
	return err
}

func retireOrphan(ctx context.Context, c call, row, parent contracts.AnnotatedSessionSummary) error {
	var exists, swarmExists, pending bool
	err := c.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM members WHERE swarm_id = ?
		AND ((session_id = ? AND (state <> 'add_failed' OR retire_step >= ?)) OR (name = ? AND state = 'adding'))),
		EXISTS (SELECT 1 FROM swarms WHERE id = ?),
		EXISTS (SELECT 1 FROM orphan_checkout_cleanup WHERE session_id = ? AND disposition = '')`,
		row.Annotation.Key, row.ID, retireArchived, row.Annotation.Name, row.Annotation.Key, row.ID).
		Scan(&exists, &swarmExists, &pending)
	if err != nil || exists || pending || row.Archived && !swarmExists {
		return err
	}
	// A switch may have moved this session from the roster into the journal.
	if owned, err := protectRestartChild(ctx, c, row); owned || err != nil {
		return err
	}
	return reconcileOrphanCheckout(ctx, c, row, parent)
}
