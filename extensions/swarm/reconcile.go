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

type swarmCheck struct {
	id, lead, state string
	expectedKey     *string
	summary         *string
	createdAt       time.Time
	members         []memberCheck
}

type memberCheck struct {
	name, kind, state, sessionID, addedBy, parentSession, requestID string
	stopSeq, addStarted                                             int64
}

const externalRetirementReason = "session_archived_or_deleted"

func (p *provider) reconcileWorkspace(
	ctx context.Context, workspace string, host sessionHost, now time.Time, frame *sdk.SessionChangedNotification,
) error {
	db, err := p.stores.open(ctx, workspace)
	if err != nil || db.readOnly {
		return err
	}
	c := call{db: db, host: pacedHost{sessionHost: host, budget: &db.hostBudget, background: true}, workspace: workspace}
	swarms, err := loadSwarmChecks(ctx, db)
	if err != nil {
		return err
	}
	catalog, err := annotatedSessions(ctx, c, "")
	if err != nil {
		return err
	}
	observePushedStop(catalog, frame)
	var result error
	for _, s := range swarms {
		result = errors.Join(result, p.reconcileSwarm(ctx, c, s, catalog, now, frame))
		if ctx.Err() != nil {
			return errors.Join(result, ctx.Err())
		}
	}
	return errors.Join(result, p.repairOrphans(ctx, c, catalog))
}

func observePushedStop(catalog map[string]contracts.AnnotatedSessionSummary, frame *sdk.SessionChangedNotification) {
	if frame == nil || frame.StoppedBy != stopActorHuman {
		return
	}
	row, ok := catalog[frame.SessionID]
	if ok && row.Annotation == frame.Annotation && row.StopSeq >= frame.StopSeq {
		row.StoppedBy = stopActorHuman
		catalog[row.ID] = row
	}
}

func (p *provider) reconcileSwarm(
	ctx context.Context, c call, s swarmCheck, catalog map[string]contracts.AnnotatedSessionSummary, now time.Time,
	frame *sdk.SessionChangedNotification,
) error {
	if s.state == stateStarting {
		return p.recoverStart(ctx, c, s, catalog[s.lead], now)
	}
	unlock, err := c.db.lockLifecycle(ctx, s.id)
	if err != nil {
		return err
	}
	defer unlock()
	if err := c.db.QueryRowContext(ctx, "SELECT state, final_summary FROM swarms WHERE id = ?", s.id).
		Scan(&s.state, &s.summary); err != nil {
		return err
	}
	if s.state == stateFinished {
		return nil
	}
	lead := catalog[s.lead]
	if err := reconcileLead(ctx, c, &s, lead, frame); err != nil || s.state == stateFinished ||
		!isSwarmLead(s.id, lead.Annotation) {
		return err
	}
	spendErr := checkSpendLimit(ctx, c, s.id, nil)
	return errors.Join(spendErr, p.reconcileOpenRoster(ctx, c, s, catalog, now))
}

func isSwarmLead(id string, annotation contracts.SessionAnnotationPayload) bool {
	return annotation.Namespace == Name && annotation.Key == id && annotation.Kind == roleLead
}

func reconcileLead(
	ctx context.Context, c call, s *swarmCheck, lead contracts.AnnotatedSessionSummary,
	frame *sdk.SessionChangedNotification,
) error {
	removed := lead.ID == "" && frame != nil && frame.WorkspaceID == c.workspace && frame.SessionID == s.lead &&
		isSwarmLead(s.id, frame.Annotation) && frame.Deleted
	if s.summary != nil || removed {
		summary := "The lead session was deleted."
		if _, err := finishSwarm(ctx, c, s.id, summary); err != nil {
			return err
		}
		s.state = stateFinished
		return nil
	}
	if lead.Archived {
		if err := pauseSwarm(ctx, c, s.id, leadArchivedCause, nil); err != nil {
			return err
		}
		s.state = statePaused
		return nil
	}
	// A scoped catalog cannot distinguish a moved lead from a missing one. Preserve the
	// roster until the operator can recover the lead or deliberately finish the swarm.
	if !isSwarmLead(s.id, lead.Annotation) && s.state == stateOpen {
		return pauseSwarm(ctx, c, s.id, leadUnavailableCause, nil)
	}
	if s.state == stateOpen && lead.StoppedBy == stopActorHuman && lead.StopSeq > leadStopSequence(*s) {
		if err := pauseSwarm(ctx, c, s.id, "operator_stopped", nil); err != nil {
			return err
		}
		s.state = statePaused
	} else if s.state == statePaused {
		return takeBackQueuedWakes(ctx, c, s.id)
	}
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
	wakeErr := settleAbandonedWakes(ctx, c.db, s.id, now.UnixMilli())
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
		result = errors.Join(result, reconcileMember(ctx, c, s.id, m, row))
	}
	wakeErr = errors.Join(wakeErr, refreshWakeStatuses(ctx, c, s.id, ""))
	return errors.Join(result, wakeErr, reconcileNotices(ctx, c, s.id, now))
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
	return errors.Join(saveMemberSnapshot(ctx, c.db, id, m.name, row), catchUpTurnSpans(ctx, c, id, m, row.Turn))
}

func retireMissingMember(ctx context.Context, c call, id string, m memberCheck) error {
	current, err := readLifecycleMember(ctx, c.db, id, m.name)
	if err != nil || current.state != stateLive || current.kind == roleLead {
		return err
	}
	if current.sessionID != m.sessionID {
		return nil
	}
	current.step = retireArchived
	current.state, current.keptReason = stateRetiring, externalRetirementReason
	// The session is already gone or archived. Journal that progress before cascading to helpers.
	if _, err := c.db.ExecContext(ctx, `UPDATE members SET state = 'retiring', retire_step = ?,
		worktree_kept_reason = CASE WHEN workspace_mode = 'own' AND worktree_path <> '' THEN ? END
		WHERE swarm_id = ? AND name = ?`, current.step, current.keptReason, id, current.name); err != nil {
		return err
	}
	_, err = retireMember(ctx, c, id, current, "")
	return err
}

func saveMemberSnapshot(
	ctx context.Context, db *swarmStore, id, name string, row contracts.AnnotatedSessionSummary,
) error {
	return db.write(ctx, func(tx *sql.Tx) error {
		var previous, previousError, kind string
		var seenStop int64
		err := tx.QueryRowContext(ctx, `SELECT activity, COALESCE(last_provider_error, ''), kind, last_stop_seq
			FROM members WHERE swarm_id = ? AND name = ? AND state = 'live'`, id, name).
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
		if kind == roleLead || !memberInterrupted(row, previous, previousError, seenStop) {
			return nil
		}
		body := fmt.Sprintf("%s is %s.", name, row.Activity)
		if row.StoppedBy == stopActorHuman && row.StopSeq > seenStop {
			body = name + " was stopped by the operator."
		}
		return reportProviderError(ctx, tx, id, body)
	})
}

func memberInterrupted(row contracts.AnnotatedSessionSummary, previous, previousError string, seenStop int64) bool {
	switch {
	case row.Activity == activityFailed:
		return previous != activityFailed || previousError != row.LastProviderError
	case row.StopSeq > seenStop && row.StoppedBy == stopActorHuman:
		return true
	case row.Activity == activityStopped && row.StoppedBy != "extension:"+Name && row.StoppedBy != "daemon":
		return previous != activityStopped || row.StopSeq > seenStop
	default:
		return false
	}
}

func writeMemberSnapshot(
	ctx context.Context, tx *sql.Tx, id, name string, row contracts.AnnotatedSessionSummary,
) error {
	_, err := tx.ExecContext(ctx, `UPDATE members SET activity = ?, pending_questions = ?, pending_approvals = ?,
		last_provider_error = NULLIF(?, ''), operator_stopped = operator_stopped OR (? > last_stop_seq AND ?),
		last_stop_seq = ?, latest_turn_id = NULLIF(?, '') WHERE swarm_id = ? AND name = ?`,
		activity(row), row.Pending.Questions, row.Pending.Approvals, row.LastProviderError,
		row.StopSeq, row.StoppedBy == stopActorHuman, row.StopSeq, sessionTurnID(row), id, name)
	return err
}

func sessionTurnID(row contracts.AnnotatedSessionSummary) string {
	if row.Turn == nil {
		return ""
	}
	return row.Turn.ID
}

func reportProviderError(ctx context.Context, tx *sql.Tx, id, body string) error {
	seq, err := appendMessage(ctx, tx, id, messageDraft{author: system, role: system, kind: kindError, body: body})
	if err != nil {
		return err
	}
	return queueProviderNotice(ctx, tx, id, fmt.Sprintf("error:%d", seq), body)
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
	var exists bool
	err := c.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM members WHERE swarm_id = ?
		AND ((session_id = ? AND (state <> 'add_failed' OR retire_step >= ?)) OR (name = ? AND state = 'adding')))`,
		row.Annotation.Key, row.ID, retireArchived, row.Annotation.Name).Scan(&exists)
	if err != nil || exists {
		return err
	}
	if !row.Archived {
		for _, method := range []sdk.HostAPIMethod{sdk.HostAPIMethodSessionsStop, sdk.HostAPIMethodSessionsArchive} {
			var reply struct{}
			if err := c.host.Request(ctx, method, target(c, row.ID), &reply); err != nil {
				if isMissingWakeSession(err) {
					break
				}
				return err
			}
		}
	}
	if parent.ID != "" && row.WorktreeID != "" && row.WorktreeID != parent.WorktreeID {
		removed, err := removeRetiredCheckout(ctx, c, row.WorktreeID, parent.ID)
		if !removed && !row.Archived {
			code, _ := hostError(err)
			slog.WarnContext(ctx, "Swarm kept an orphan member checkout", "session_id", row.ID,
				"worktree_id", row.WorktreeID, "reason", firstNonempty(code, "worktree_removal_failed"))
		}
		return ctx.Err()
	}
	return nil
}
