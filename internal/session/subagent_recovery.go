package session

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/store"
)

func (s *subagentService) Recover(ctx context.Context) error {
	if err := s.recoverIsolationCleanup(ctx); err != nil {
		return err
	}
	// Every reservation that exists at boot belongs to the previous daemon run
	// unless this process is still delegating it (an in-memory flight).
	stale, err := s.store.ListStaleReserved(ctx, s.now().Add(time.Nanosecond))
	if err != nil {
		return err
	}
	for i := range stale {
		row := &stale[i]
		if s.inFlight(row.ID) || (row.ChildSessionID != nil && RestartResumeBlocked(ctx, *row.ChildSessionID)) {
			continue
		}
		if row.Isolation == SubagentIsolationWorktree {
			s.recoveryResult(ctx, row.ID, "isolation", s.recoverIsolation(ctx, row))
			continue
		}
		child := ""
		if row.ChildSessionID != nil {
			child = *row.ChildSessionID
		}
		s.recoveryResult(ctx, row.ID, "stale_reservation", s.failRecovered(ctx, row, child, nil))
	}
	if err := s.recoverRunning(ctx); err != nil {
		return err
	}
	s.recoveryResult(ctx, "", "child_activity", s.recoverChildActivity(ctx))
	if err := s.recoverNativeRows(ctx); err != nil {
		return err
	}
	if err := s.recoverWakes(ctx); err != nil {
		return err
	}
	if err := s.recoverPending(ctx); err != nil {
		return err
	}
	orphans, err := s.store.ListOrphanSubagentSessions(ctx)
	if err != nil {
		return err
	}
	for _, child := range orphans {
		s.recoveryResult(ctx, child, "orphan_stopped", s.runtime.Stop(ctx, child))
	}
	return nil
}

func (s *subagentService) recoverRunning(ctx context.Context) error {
	rows, err := s.store.ListUnfinalizedDelegated(ctx)
	if err != nil {
		return err
	}
	for i := range rows {
		row := &rows[i]
		if row.Status == store.SubagentStatusQueued ||
			(row.ChildSessionID != nil && RestartResumeBlocked(ctx, *row.ChildSessionID)) {
			continue
		}
		if row.ChildSessionID == nil {
			if s.inFlight(row.ID) {
				continue
			}
			// The delegation never linked a child session: the start failed after the
			// reservation and the settlement was lost. Nothing can resume it, so settle
			// the row instead of leaving it running for the life of the daemon. Isolated
			// rows keep their own path, which also releases the worktree and wakes the
			// parent.
			if row.Isolation == SubagentIsolationWorktree {
				if err := s.recoverOrphanedIsolation(ctx, row); err != nil {
					s.recoveryResult(ctx, row.ID, "orphaned_isolation", err)
				}
				continue
			}
			s.recoveryResult(ctx, row.ID, "orphaned_delegation", s.failRecovered(ctx, row, "", nil))
			continue
		}
		if row.Isolation == SubagentIsolationWorktree {
			s.recoveryResult(ctx, row.ID, "isolation", s.recoverIsolation(ctx, row))
			continue
		}
		s.recoveryResult(ctx, row.ID, "child_reconciled", s.recoverChild(ctx, row))
	}
	return nil
}

// recoverOrphanedIsolation settles an isolated row whose start never linked a
// child. A failed rollback must not keep the row running until the next boot:
// the row still settles and the parent still wakes, while the checkout stays
// queued for recoverIsolationCleanup, which retries the rollback from disk.
func (s *subagentService) recoverOrphanedIsolation(ctx context.Context, row *store.SessionSubagent) error {
	if err := s.recoverIsolation(ctx, row); err != nil {
		s.recoveryResult(ctx, row.ID, "orphaned_isolation_compensation", err)
		// The cleanup recovery only selects rows marked pending, so the marker has
		// to be durable before the row becomes terminal. When it cannot be written,
		// keep the row running for the next boot instead of finalizing a checkout
		// nobody will collect.
		if markErr := s.markWorktreeCleanupPending(ctx, row.ID); markErr != nil {
			s.recoveryResult(ctx, row.ID, "orphaned_isolation_cleanup_marker", markErr)
			return nil
		}
		return s.settleRecoveredIsolation(ctx, row, subagentRecoveredInterrupted)
	}
	return nil
}

func (s *subagentService) recoverChild(ctx context.Context, row *store.SessionSubagent) error {
	snap, err := s.runtime.Snapshot(ctx, *row.ChildSessionID)
	if errors.Is(err, ErrSessionNotFound) {
		return err
	}
	if err != nil || snap.quotaWaitErr != nil {
		if restartFilter(ctx).delegated != nil {
			// Keep the boot dependencies even when the first snapshot has no lineage.
			return s.scheduleChildRestart(ctx, row, snap)
		}
		// The result of a child that waits is the refused turn. Read the wait before any result.
		s.retryAfterChildQuotaRead("recover", *row.ChildSessionID, false,
			func(ctx context.Context, row *store.SessionSubagent, _ bool) error { return s.recoverChild(ctx, row) })
		if err != nil {
			return err
		}
		return childQuotaReadError(*row.ChildSessionID, snap.quotaWaitErr)
	}
	if snap.WaitingForQuota {
		return nil
	}
	interrupted := snap.Info.State == StateStopped && snap.Info.StopReason == store.StopShutdown
	if snap.Delivering || (interrupted && row.PendingTask == nil) {
		return s.scheduleChildRestart(ctx, row, snap)
	}
	return s.recoverChildAdmission(ctx, row, nil)
}

func (s *subagentService) recoverChildAdmission(
	ctx context.Context, row *store.SessionSubagent, recovery *childRestart,
) error {
	admitted, err := s.runtime.HasAdmission(ctx, row)
	if row.Isolation == SubagentIsolationWorktree {
		admitted, err = s.hasIsolatedAdmission(ctx, row)
	}
	if err != nil {
		return err
	}
	if !admitted {
		if row.PendingTask == nil {
			return s.failRecovered(ctx, row, *row.ChildSessionID, recovery)
		}
		if err := s.runtime.Admit(ctx, row, s.firstPrompt(ctx, row, *row.PendingTask), true); err != nil {
			return errors.Join(err, s.failRecovered(ctx, row, *row.ChildSessionID, recovery))
		}
	}
	if row.PendingTask != nil {
		if err := s.markFirstPromptAdmitted(ctx, row.ID); err != nil {
			return err
		}
	}
	_, err = s.settleChildAndParents(ctx, *row.ChildSessionID, false, recovery)
	return err
}

// failRecovered settles a delegation the previous daemon run abandoned. Unlike a
// live delegate call, no caller is left to receive the failure, so the parent
// is told through an ordinary wake (always, whatever the original wait policy).
func (s *subagentService) failRecovered(
	ctx context.Context, row *store.SessionSubagent, child string, recovery *childRestart,
) error {
	failed, changed, err := s.settleDelegationFailure(ctx, row, child, errors.New(subagentRecoveredInterrupted))
	if changed && recovery != nil {
		recovery.finalizedID = row.ID
		recovery.failedAdmission = true
	}
	if err != nil || !changed {
		return err
	}
	wakeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	unlock := s.lock(row.ParentSessionID)
	defer unlock()
	if err := s.ensureRecoveryWake(wakeCtx, &failed.SessionSubagent); err != nil {
		return err
	}
	return s.planDelivery(wakeCtx, &failed.SessionSubagent)
}

func (s *subagentService) ensureRecoveryWake(ctx context.Context, row *store.SessionSubagent) error {
	if row.WakePolicy == store.SubagentWakePolicyAlways {
		return nil
	}
	upgraded, err := s.store.UpgradeWakePolicy(ctx, row.ID)
	if err != nil {
		return err
	}
	*row = upgraded
	return nil
}

func (s *subagentService) inFlight(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.flights[id] != nil
}

// recoverNative settles the unfinalized native rows of one parent turn.
func (s *subagentService) recoverNative(ctx context.Context, rows []store.SessionSubagent) error {
	parent, turn := rows[0].ParentSessionID, rows[0].ParentTurnID
	if active, err := s.nativeTurnActive(ctx, parent, turn); err != nil || active {
		return err
	}
	calls, err := s.readNativeReplay(ctx, rows, true)
	if err != nil {
		return err
	}
	unlock := s.lock(parent)
	if active, err := s.nativeTurnActive(ctx, parent, turn); err != nil || active {
		unlock()
		return err
	}
	// A row error leaves its siblings' ownership and evidence intact.
	current, replayErr := s.applyNativeReplay(ctx, rows, calls)
	errs := []error{replayErr}
	for i := range current {
		row := &current[i]
		if ctx.Err() != nil {
			break
		}
		if err := s.finalizeInterruptedNative(ctx, row); err != nil {
			errs = append(errs, fmt.Errorf("session: interrupt native row %s: %w", row.ID, err))
		}
	}
	// Let the persisted live count decide whether the parent can settle,
	// even after an individual projection or interruption failed.
	err = ctx.Err()
	if err == nil {
		err = s.settleParent(ctx, parent)
	}
	unlock()
	if err == nil {
		err = s.OnChildSettled(ctx, parent)
	}
	return errors.Join(append(errs, err)...)
}

func (s *subagentService) nativeTurnActive(ctx context.Context, parent, turn string) (bool, error) {
	snap, err := s.runtime.Snapshot(ctx, parent)
	if errors.Is(err, ErrSessionNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("session: check native parent turn %q: %w", turn, err)
	}
	return snap.Active && snap.TurnID == turn, nil
}

func (s *subagentService) replayNativeResults(ctx context.Context, rows []store.SessionSubagent) error {
	calls, err := s.readNativeReplay(ctx, rows, false)
	if err != nil {
		return err
	}
	unlock := s.lock(rows[0].ParentSessionID)
	defer unlock()
	_, err = s.applyNativeReplay(ctx, rows, calls)
	return errors.Join(err, ctx.Err())
}

func (s *subagentService) recoverWakes(ctx context.Context) error {
	wakes, err := s.store.ListOpenWakes(ctx)
	if err != nil {
		return err
	}
	for _, wake := range wakes {
		if RestartResumeBlocked(ctx, wake.ParentSessionID) {
			continue
		}
		s.recoveryResult(ctx, wake.WakeMessageID, "wake_reconciled", s.recoverWake(ctx, wake))
	}
	return nil
}

func (s *subagentService) recoverWake(ctx context.Context, wake store.SessionSubagentWake) error {
	snap, err := s.runtime.Snapshot(ctx, wake.ParentSessionID)
	if err != nil && !errors.Is(err, ErrSessionNotFound) {
		return err
	}
	if snap.Info != nil && (snap.Info.State == StateStarting ||
		(snap.Info.State == StateStopping && !parentStoppingByRequest(snap.Info))) {
		return nil
	}
	if !subagentParentAcceptsWake(snap.Info) {
		return s.OnParentStopped(ctx, wake.ParentSessionID)
	}
	unlock := sync.OnceFunc(s.lock(wake.ParentSessionID))
	defer unlock()
	current, rows, err := s.store.GetWake(ctx, wake.WakeMessageID)
	if err != nil {
		return err
	}
	if current.State == store.SubagentWakeStateSettled || current.State == store.SubagentWakeStateCanceled {
		return nil
	}
	input, err := s.runtime.WakeInput(ctx, current)
	if err != nil {
		return err
	}
	switch input.Status {
	case store.SessionInputQueueStatusFailed:
		return s.failWake(ctx, wake.ParentSessionID, wake.WakeMessageID)
	case store.SessionInputQueueStatusCanceled:
		return s.settleWake(ctx, wake.ParentSessionID, wake.WakeMessageID, true)
	case store.SessionInputQueueStatusQueued, store.SessionInputQueueStatusDispatching:
		return nil
	case store.SessionInputQueueStatusSent:
		// Snapshot takes lifecycle locks and transcript reads can wait for stop
		// finalization. Let lifecycle callbacks settle the wake during those reads.
		unlock()
		return s.recoverSentWake(ctx, &current, input.TurnID)
	}
	if current.State == store.SubagentWakeStateDispatched {
		switch current.Route {
		case store.SubagentWakeRouteQueue:
			return s.failWake(ctx, wake.ParentSessionID, wake.WakeMessageID)
		case store.SubagentWakeRouteSteer:
			if err := s.store.MarkWakeSteerRequeued(ctx, current.WakeMessageID); err != nil {
				return err
			}
		}
	}
	return s.deliver(ctx, current, rows, true)
}

// A sent wake stays in flight only while the parent is running the turn that consumed it.
func (s *subagentService) recoverSentWake(
	ctx context.Context, wake *store.SessionSubagentWake, turnID string,
) error {
	// Dispatch releases the parent lock before submission. Only a snapshot taken
	// after reading the sent receipt can identify the turn that consumed it.
	snap, err := s.runtime.Snapshot(ctx, wake.ParentSessionID)
	if errors.Is(err, ErrSessionNotFound) {
		return s.OnParentStopped(ctx, wake.ParentSessionID)
	}
	if err != nil {
		return fmt.Errorf("session: read parent turn for wake %q: %w", wake.WakeMessageID, err)
	}
	// Finishing a prompt clears activity before it releases the current turn ID.
	// A stopping parent can still commit a successful result before cancellation.
	running := snap.Active && turnID != "" && snap.TurnID == turnID && snap.Info != nil &&
		(snap.Info.State == StateActive || snap.Info.State == StateStopping)
	var completed bool
	if !running {
		completed, err = s.runtime.WakeTurnCompleted(ctx, wake.ParentSessionID, turnID)
		if err != nil {
			return fmt.Errorf("session: check completion of wake turn %q: %w", turnID, err)
		}
	}

	unlock := s.lock(wake.ParentSessionID)
	defer unlock()
	current, _, err := s.store.GetWake(ctx, wake.WakeMessageID)
	if err != nil {
		return fmt.Errorf("session: recheck sent wake %q: %w", wake.WakeMessageID, err)
	}
	if current.InputEntryID != wake.InputEntryID || current.State == store.SubagentWakeStateSettled ||
		current.State == store.SubagentWakeStateCanceled {
		return nil
	}
	if running {
		return s.store.MarkWakeDispatched(ctx, wake.WakeMessageID)
	}
	// If the daemon died before the turn completed, return the rows to pending for the next resume.
	return s.settleWake(ctx, wake.ParentSessionID, wake.WakeMessageID, !completed)
}

func (s *subagentService) recoverPending(ctx context.Context) error {
	pending, err := s.store.ListPending(ctx, "")
	if err != nil {
		return err
	}
	// A successor claims every pending row for its parent in one batch. Save all
	// retained checkout facts before composing any parent's completion message.
	seen := make(map[string]bool)
	for i := range pending {
		row := &pending[i]
		factsErr := s.recoverDeletedChildFacts(ctx, row)
		if factsErr != nil && !errors.Is(factsErr, store.ErrSubagentNotFound) {
			s.recoveryResult(ctx, row.ID, "deleted_child_facts", factsErr)
			// Keep this parent's batch pending, without blocking other recovery or boot.
			if !seen[row.ParentSessionID] && !RestartResumeBlocked(ctx, row.ParentSessionID) {
				s.retryWakeAfter(row.ParentSessionID, s.recoveryRetryDelay)
			}
			seen[row.ParentSessionID] = true
		}
	}
	for i := range pending {
		row := &pending[i]
		if seen[row.ParentSessionID] || RestartResumeBlocked(ctx, row.ParentSessionID) {
			continue
		}
		seen[row.ParentSessionID] = true
		snap, err := s.runtime.Snapshot(ctx, row.ParentSessionID)
		if err != nil && !errors.Is(err, ErrSessionNotFound) {
			s.recoveryResult(ctx, row.ID, "pending_snapshot", err)
			continue
		}
		if snap.Active {
			continue
		}
		s.recoveryResult(ctx, row.ID, "pending_claimed", s.OnParentTurnSettled(ctx, row.ParentSessionID, ""))
	}
	return nil
}

func (s *subagentService) recoverDeletedChildFacts(ctx context.Context, row *store.SessionSubagent) error {
	if row.ChildSessionID != nil || !store.IsSubagentStatusTerminal(row.Status) ||
		row.WorktreeState().ID == "" || row.WorktreeState().Facts.PRStatus != "" {
		return nil
	}
	// Observation fills the checkout facts in place, so the persisted row keeps
	// its own pre-observation copy: persistTerminalWorktreeFacts only writes
	// when the observed facts are newer than the stored ones.
	current := *row
	observed := s.observeSettledWorktree(ctx, row)
	unlock := s.lock(row.ParentSessionID)
	defer unlock()
	_, err := s.persistTerminalWorktreeFacts(ctx, observed, &current)
	return err
}

// A retry must save every retained checkout's facts before successor composes the
// parent's batch. Observation stays outside the parent lock, as it does at boot.
func (s *subagentService) recoverPendingFacts(ctx context.Context, parent string) error {
	pending, err := s.store.ListPending(ctx, parent)
	if err != nil {
		return err
	}
	for i := range pending {
		row := &pending[i]
		if err := s.recoverDeletedChildFacts(ctx, row); err != nil && !errors.Is(err, store.ErrSubagentNotFound) {
			return err
		}
	}
	return nil
}

func (s *subagentService) recoveryResult(ctx context.Context, id, reason string, err error) {
	if err != nil {
		s.logger.ErrorContext(ctx, "subagent.recovery_failed", "id", id, "reason", reason, "error", err)
		return
	}
	s.logger.InfoContext(ctx, "subagent.recovered", "id", id, "reason", reason)
}
