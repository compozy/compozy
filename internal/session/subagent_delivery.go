package session

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
)

const (
	subagentPlanNone    = string(ChecksNone)
	subagentPlanDispose = "dispose"
)
const subagentWakeKind = "subagent_wake"

func parentStoppingByRequest(info *Info) bool {
	return info != nil && info.State == StateStopping &&
		(info.StopCause == CauseUserRequested || info.StopReason == store.StopUserCanceled)
}

func planSubagentDelivery(row *store.SessionSubagent, parent subagentSnapshot, dispatched bool) string {
	if store.IsSubagentDeliveryFinal(row.Delivery) {
		return subagentPlanNone
	}
	if parentStoppingByRequest(parent.Info) {
		return subagentPlanDispose
	}
	if parent.Info != nil && (parent.Info.State == StateStopping || parent.Info.State == StateStarting) {
		return store.SubagentDeliveryPending
	}
	if !subagentParentAcceptsWake(parent.Info) {
		return subagentPlanDispose
	}
	if row.WakePolicy == store.SubagentWakePolicySettledOnly && parent.Active && parent.TurnID == row.ParentTurnID {
		return subagentPlanNone
	}
	if dispatched {
		return store.SubagentDeliveryPending
	}
	return "claim"
}

// A daemon interruption suspends delivery until the parent resumes.
// Explicit stops still dispose results through the ordinary stop cascade.
func subagentParentAcceptsWake(info *Info) bool {
	return info != nil && (info.State == StateActive || info.State == StateStarting ||
		(info.State == StateStopped && (info.StopReason == store.StopShutdown || info.StopReason == store.StopAgentCrashed)))
}

// planDelivery routes a settled result to its parent. A step that fails before the claim parks the
// row, because only the row knows that the parent still waits.
func (s *subagentService) planDelivery(ctx context.Context, row *store.SessionSubagent) error {
	err := s.routeDelivery(ctx, row)
	if err == nil {
		return nil
	}
	if parkErr := s.retrySubagentWrite(ctx, func(ctx context.Context) error {
		return s.store.SetPending(ctx, []string{row.ID})
	}); parkErr != nil {
		return errors.Join(err, parkErr)
	}
	// SetPending only changes unclaimed rows. The pending retry cannot see a
	// committed claim if both the wake read and its release failed.
	current, readErr := s.store.GetSubagent(ctx, row.WorkspaceID, row.ID)
	if current.Delivery == store.SubagentDeliveryClaimed {
		return err
	}
	s.deferWakeRetry(ctx, row.ParentSessionID, slog.String("subagent_id", row.ID), err)
	if readErr != nil {
		return errors.Join(err, readErr)
	}
	return nil
}

func (s *subagentService) routeDelivery(ctx context.Context, row *store.SessionSubagent) error {
	snap, err := s.runtime.Snapshot(ctx, row.ParentSessionID)
	if err != nil && !errors.Is(err, ErrSessionNotFound) {
		return err
	}
	wakes, err := s.parentWakes(ctx, row.ParentSessionID)
	if err != nil {
		return err
	}
	dispatched := false
	for _, wake := range wakes {
		if wake.ParentSessionID == row.ParentSessionID && wake.State == store.SubagentWakeStateDispatched {
			dispatched = true
		}
	}
	switch planSubagentDelivery(row, snap, dispatched) {
	case subagentPlanNone:
		return nil
	case subagentPlanDispose:
		return s.dispose(ctx, store.SubagentDisposeFilter{ParentSessionID: row.ParentSessionID, IDs: []string{row.ID}})
	case store.SubagentDeliveryPending:
		if err := s.store.SetPending(ctx, []string{row.ID}); err != nil {
			return err
		}
		return s.publishID(ctx, row.WorkspaceID, row.ID)
	default:
		return s.claim(ctx, row.ParentSessionID, []string{row.ID})
	}
}

func (s *subagentService) claim(ctx context.Context, parent string, ids []string) error {
	var deferred []string
	ids = slices.DeleteFunc(slices.Clone(ids), func(id string) bool {
		if s.deletingDelivery(id) {
			deferred = append(deferred, id)
			return true
		}
		return false
	})
	if len(deferred) > 0 {
		if err := s.store.SetPending(ctx, deferred); err != nil {
			return err
		}
	}
	if len(ids) == 0 {
		return nil
	}
	id, err := s.newID()
	if err != nil {
		return err
	}
	opened, err := s.store.OpenOrJoinWake(ctx, parent, ids, id)
	if err != nil {
		return err
	}
	wake, rows, err := s.store.GetWake(ctx, opened.WakeMessageID)
	if err != nil {
		return s.releaseClaim(ctx, opened, err)
	}
	if slices.ContainsFunc(rows, func(row store.SessionSubagent) bool { return s.deletingDelivery(row.ID) }) {
		// Joining an existing batch can bring back a member whose deletion now
		// suppresses delivery. Return the batch to pending and reclaim only the
		// available members, preserving retry attempts through the existing owner.
		if err := s.runtime.CancelWake(ctx, wake); err != nil {
			return err
		}
		pending, err := s.settleWakeRows(ctx, wake.WakeMessageID, true)
		if err != nil {
			return s.deferWake(ctx, wake, err)
		}
		var available []string
		for i := range pending {
			row := &pending[i]
			s.publish(ctx, row)
			if !s.deletingDelivery(row.ID) {
				available = append(available, row.ID)
			}
		}
		return s.claim(ctx, parent, available)
	}
	for i := range rows {
		row := &rows[i]
		s.publish(ctx, row)
	}
	if wake.InputEntryID != "" {
		if err := s.rewriteWake(ctx, wake, rows); err != nil {
			return s.releaseClaim(ctx, wake, err)
		}
		return nil
	}
	if wake.Route == store.SubagentWakeRouteSteer {
		return nil
	}
	return s.deliver(ctx, wake, rows, false)
}

// releaseClaim takes back the rows of an open wake whose input does not name each of them. Only pending
// rows are retried, so a claimed row without an input would stay silent until the daemon restarts.
func (s *subagentService) releaseClaim(ctx context.Context, wake store.SessionSubagentWake, cause error) error {
	if err := s.retrySubagentWrite(ctx, func(ctx context.Context) error {
		return s.runtime.CancelWake(ctx, wake)
	}); err != nil {
		return errors.Join(cause, err)
	}
	return s.deferWake(ctx, wake, cause)
}

func subagentWakeText(rows []store.SessionSubagent) string {
	rows = append([]store.SessionSubagent(nil), rows...)

	slices.SortStableFunc(rows, func(a, b store.SessionSubagent) int {
		if a.SettledAt == nil || b.SettledAt == nil {
			return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.ID, b.ID))
		}
		return cmp.Or(a.SettledAt.Compare(*b.SettledAt), cmp.Compare(a.ID, b.ID))
	})
	var lines []string
	for i := range rows {
		row := &rows[i]
		title := strings.Join(strings.Fields(strings.ReplaceAll(row.Title, "\"", "'")), " ")
		line := fmt.Sprintf("Subagent %q (%s) finished: %s.", title, row.ID, row.Status)
		if row.Isolation == SubagentIsolationWorktree && row.WorktreeState().Branch != "" {
			line += " Branch " + row.WorktreeState().Branch
			switch {
			case row.WorktreeState().Facts.PRURL != "":
				line += "; PR " + row.WorktreeState().Facts.PRURL + "."
			case row.WorktreeState().Facts.PRStatus == string(ChecksNone):
				line += "."
			default:
				line += "; PR status unknown."
			}
		}
		lines = append(lines, line)
	}
	suffix := "Call compozy__subagent_status to read each result."
	if len(rows) == 1 {
		suffix = "Call compozy__subagent_status to read its result."
	}
	return strings.Join(append(lines, suffix), "\n")
}
func subagentWakeMeta(rows []store.SessionSubagent) acp.PromptSyntheticMeta {
	ids := make([]string, 0, len(rows))
	for i := range rows {
		row := &rows[i]
		ids = append(ids, row.ID)
	}
	return acp.PromptSyntheticMeta{Kind: subagentWakeKind, SubagentIDs: ids, Reason: "subagent_settled"}
}

func (s *subagentService) rewriteWake(
	ctx context.Context,
	wake store.SessionSubagentWake,
	rows []store.SessionSubagent,
) error {
	if len(rows) == 0 {
		return s.runtime.CancelWake(ctx, wake)
	}
	metadata, err := json.Marshal(subagentWakeMeta(rows))
	if err != nil {
		return err
	}
	return s.retrySubagentWrite(ctx, func(ctx context.Context) error {
		return s.store.RewriteSubagentWakeInput(ctx, wake.WakeMessageID, subagentWakeText(rows), metadata)
	})
}
func canSteerSubagentWake(parent subagentSnapshot, rows []store.SessionSubagent) bool {
	if !parent.Active || !parent.CanSteer || parent.UserSteer {
		return false
	}
	for i := range rows {
		row := &rows[i]
		if row.WakePolicy != store.SubagentWakePolicyAlways {
			return false
		}
	}
	return true
}

func (s *subagentService) deliver(
	ctx context.Context,
	wake store.SessionSubagentWake,
	rows []store.SessionSubagent,
	forceQueue bool,
) error {
	snap, err := s.runtime.Snapshot(ctx, wake.ParentSessionID)
	if err != nil {
		return s.deferWake(ctx, wake, err)
	}
	if !forceQueue && canSteerSubagentWake(snap, rows) {
		if err := s.store.SetWakeInput(ctx, wake.WakeMessageID, store.SubagentWakeRouteSteer, ""); err != nil {
			return s.deferWake(ctx, wake, err)
		}
		if err := s.store.MarkWakeDispatched(ctx, wake.WakeMessageID); err != nil {
			return s.deferWake(ctx, wake, err)
		}
		attempt, steerErr := s.runtime.Steer(
			ctx,
			wake.ParentSessionID,
			snap.TurnID,
			wake.WakeMessageID,
			subagentWakeText(rows),
		)
		if steerErr == nil && attempt.Attempt == acp.SteerAttemptPendingInjection {
			if attempt.Completion == nil {
				s.mu.Lock()
				if s.steerTurns == nil {
					s.steerTurns = make(map[string]string)
				}
				s.steerTurns[wake.WakeMessageID] = snap.TurnID
				s.mu.Unlock()
				return nil
			}
			s.launch(func() {
				select {
				case <-s.ctx.Done():
					return
				case err, ok := <-attempt.Completion:
					s.logError(
						s.ctx,
						"steer_outcome",
						s.OnSteerOutcome(s.ctx, wake.ParentSessionID, wake.WakeMessageID, ok && err == nil),
					)
				}
			})
			return nil
		}
		return s.steerOutcome(ctx, wake.WakeMessageID, steerErr == nil && attempt.Attempt == acp.SteerAttemptInjected)
	}
	if snap.UserSteer {
		s.logger.InfoContext(
			ctx,
			"subagent.wake_route_fallback",
			"reason",
			"steer_slot_taken",
			"parent_session_id",
			wake.ParentSessionID,
		)
	}
	entry, err := s.runtime.QueueWake(ctx, wake, rows)
	if err != nil {
		return s.deferWake(ctx, wake, err)
	}
	s.clearWakeFailures(wake.ParentSessionID)
	// The queue already holds the wake under its message ID, so only its identity can be missing.
	return s.retrySubagentWrite(ctx, func(ctx context.Context) error {
		return s.store.SetWakeInput(ctx, wake.WakeMessageID, store.SubagentWakeRouteQueue, entry)
	})
}

// subagentWakeDeferRetrySteps scales the wake retry delay while the parent's
// input queue has no room (5 × 200 ms).
const subagentWakeDeferRetrySteps = 5

// deferWake returns the rows of an undelivered wake to pending and retries it
// later. Neither a full queue nor a failed write is a failed turn, so it does
// not consume the wake's attempts.
func (s *subagentService) deferWake(ctx context.Context, wake store.SessionSubagentWake, cause error) error {
	var rows []store.SessionSubagent
	if err := s.retrySubagentWrite(ctx, func(ctx context.Context) error {
		settled, err := s.settleWakeRows(ctx, wake.WakeMessageID, true)
		rows = settled
		return err
	}); err != nil {
		return errors.Join(cause, err)
	}
	for i := range rows {
		row := &rows[i]
		s.publish(ctx, row)
	}
	s.deferWakeRetry(ctx, wake.ParentSessionID, slog.String("wake_message_id", wake.WakeMessageID), cause)
	return nil
}

// deferWakeRetry schedules the next claim of the pending rows of parent and explains the delay.
func (s *subagentService) deferWakeRetry(ctx context.Context, parent string, owner slog.Attr, cause error) {
	queueFull := errors.Is(cause, store.ErrSessionInputQueueFull)
	level, reason := slog.LevelWarn, "delivery_failed"
	if queueFull {
		level, reason = slog.LevelInfo, "input_queue_full"
	}
	s.logger.LogAttrs(ctx, level, "subagent.wake_deferred", slog.String("reason", reason),
		slog.String("parent_session_id", parent), owner, slog.Any("error", cause))
	if queueFull {
		s.retryWake(parent, subagentWakeDeferRetrySteps)
		return
	}
	s.retryFailedWake(parent)
}

func (s *subagentService) publishID(ctx context.Context, workspace, id string) error {
	row, err := s.store.GetSubagent(ctx, workspace, id)
	if err == nil {
		s.publish(ctx, &row)
	}
	return err
}
func (s *subagentService) dispose(ctx context.Context, filter store.SubagentDisposeFilter) error {
	members, err := s.parentRows(ctx, filter.ParentSessionID)
	if err != nil {
		return err
	}
	rows, err := s.store.Dispose(ctx, filter)
	if err != nil {
		return err
	}
	disposed := make(map[string]bool, len(rows))
	for i := range rows {
		row := &rows[i]
		disposed[row.ID] = true
		s.publish(ctx, row)
	}
	remaining := make(map[string]bool)
	for i := range members {
		row := &members[i]
		if row.WakeMessageID != nil && row.Delivery == store.SubagentDeliveryClaimed {
			id := *row.WakeMessageID
			remaining[id] = remaining[id] || !disposed[row.ID]
		}
	}
	for id, claimed := range remaining {
		if !claimed {
			s.forgetSteer(id)
		}
	}
	return nil
}
