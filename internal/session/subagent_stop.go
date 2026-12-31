package session

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/store"
)

func (s *subagentService) Cancel(
	ctx context.Context,
	actor SubagentActor,
	id, _ string,
) (SubagentCancelOutcome, error) {
	workspace := ""
	if actor.Kind == string(PromptCancelAgent) {
		if actor.Caller == nil {
			return SubagentCancelOutcome{}, ErrSubagentNotFound
		}
		// Canceling owned work needs ownership, not a live turn: an agent may
		// cancel over HTTP/UDS between turns, where no turn id exists.
		if err := s.callerSession(ctx, *actor.Caller); err != nil {
			return SubagentCancelOutcome{}, err
		}
		workspace = actor.Caller.WorkspaceID
	} else if actor.Kind != SubagentActorOperator {
		return SubagentCancelOutcome{}, ErrSubagentNotFound
	}
	var row store.SessionSubagent
	var err error
	if workspace == "" {
		row, err = s.internalRow(ctx, id)
	} else {
		row, err = s.store.GetSubagent(ctx, workspace, id)
	}
	if errors.Is(err, store.ErrSubagentNotFound) {
		return SubagentCancelOutcome{}, ErrSubagentNotFound
	}
	if err != nil {
		return SubagentCancelOutcome{}, err
	}
	if actor.Kind == string(PromptCancelAgent) && row.ParentSessionID != actor.Caller.SessionID {
		return SubagentCancelOutcome{}, ErrSubagentNotFound
	}
	if row.Origin == store.SubagentOriginProviderNative {
		return SubagentCancelOutcome{}, ErrSubagentNotCancelable
	}
	if store.IsSubagentStatusTerminal(row.Status) {
		// A terminal row can still own a running child: that residual lane is
		// exactly what cancellation must retire.
		return s.retireCanceledChild(ctx, &row, row.Status)
	}
	unlock := s.lock(row.ParentSessionID)
	// Delegation links the child and settlement finalizes the row under this
	// lock, so the pre-lock read can be stale: act on the current row.
	row, err = s.store.GetSubagentByID(ctx, id)
	if err != nil {
		unlock()
		return SubagentCancelOutcome{}, err
	}
	if store.IsSubagentStatusTerminal(row.Status) {
		unlock()
		return s.retireCanceledChild(ctx, &row, row.Status)
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	err = s.dispose(ctx, store.SubagentDisposeFilter{ParentSessionID: row.ParentSessionID, IDs: []string{id}})
	if err == nil {
		err = s.finalizeCanceled(ctx, &row)
	}

	unlock()
	if err != nil {
		return SubagentCancelOutcome{}, err
	}
	s.propagateUnlinkedSettlement(ctx, &row)
	return s.retireCanceledChild(ctx, &row, "cancel_requested")
}

// An unlinked reservation has no child runtime to propagate the last
// descendant's settlement. Reconcile its parent after releasing its lock.
func (s *subagentService) propagateUnlinkedSettlement(ctx context.Context, row *store.SessionSubagent) {
	if row.ChildSessionID != nil {
		return
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), subagentFinalizeBudget)
	defer cancel()
	s.logError(cleanup, "unlinked_parent_settlement", s.OnChildSettled(cleanup, row.ParentSessionID))
}

// retireCanceledChild freezes every live descendant before any stop signal can
// turn an in-flight delegation admission into a provider failure, and retires
// the child even when that cleanup fails: a canceled row must not leave a live
// session behind. Both steps own a bounded context, so a canceled request
// cannot cut the cleanup short.
func (s *subagentService) retireCanceledChild(
	ctx context.Context,
	row *store.SessionSubagent,
	status string,
) (SubagentCancelOutcome, error) {
	outcome := SubagentCancelOutcome{ID: row.ID, Status: status}
	if row.ChildSessionID == nil {
		return outcome, nil
	}
	cleanup, cancelCleanup := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancelCleanup()
	descendantErr := s.cancelDescendants(cleanup, *row.ChildSessionID)
	if descendantErr != nil {
		descendantErr = fmt.Errorf("session: cancel descendants of %s: %w", *row.ChildSessionID, descendantErr)
	}
	return outcome, errors.Join(descendantErr, s.stopChildSession(cleanup, *row.ChildSessionID))
}

// stopBudget covers the whole cooperative stop ladder: a shorter bound would
// make Cancel return before forced termination even starts.
func (s *subagentService) stopBudget() time.Duration {
	if s.runtime != nil {
		if budget := s.runtime.TerminationBudget(); budget > 0 {
			return budget
		}
	}
	return defaultLifecycleTimeout
}

// stopChildSession retires a child session with its own bounded context: the
// cancel request may arrive with a context that is already expiring, and an
// already stopped session is not a failure.
func (s *subagentService) stopChildSession(ctx context.Context, child string) error {
	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.stopBudget())
	defer cancel()
	err := s.runtime.Stop(stopCtx, child)
	if errors.Is(err, ErrSessionNotActive) || errors.Is(err, ErrSessionNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("session: stop subagent child %s: %w", child, err)
	}
	return nil
}

func (s *subagentService) suppressParentWakes(ctx context.Context, parent string) error {
	wakes, err := s.parentWakes(ctx, parent)
	if err != nil {
		return err
	}
	disposed, err := s.store.Dispose(ctx, store.SubagentDisposeFilter{ParentSessionID: parent})
	for i := range disposed {
		s.publish(ctx, &disposed[i])
	}
	for _, wake := range wakes {
		err = errors.Join(err, s.runtime.CancelWake(ctx, wake))
		_, settleErr := s.settleWakeRows(ctx, wake.WakeMessageID, true)
		err = errors.Join(err, settleErr)
	}
	return err
}

func (s *subagentService) OnParentStopped(ctx context.Context, parent string) error {
	return s.onParentStopped(ctx, parent, nil)
}

// cancelParentDelegates settles the rows of a stopped parent and returns those that own a
// delegated child session. It returns the rows also when a part of the cleanup fails.
func (s *subagentService) cancelParentDelegates(
	ctx context.Context, parent string, current func() bool,
) ([]store.SessionSubagent, error) {
	defer s.lock(parent)()
	if current != nil && !current() {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	if err := s.interruptNative(ctx, parent, ""); err != nil {
		return nil, err
	}
	rows, err := s.parentRows(ctx, parent)
	if err != nil {
		return nil, err
	}
	// Catch reservations and wake claims that were in flight at stop commit.
	err = s.suppressParentWakes(ctx, parent)
	for i := range rows {
		row := &rows[i]
		if row.Origin == store.SubagentOriginDelegated && !store.IsSubagentStatusTerminal(row.Status) {
			err = errors.Join(err, s.finalizeCanceled(ctx, row))
		}
	}
	return slices.DeleteFunc(rows, func(row store.SessionSubagent) bool {
		return row.Origin != store.SubagentOriginDelegated || row.ChildSessionID == nil
	}), err
}

// stopDelegateTree waits until every session that the stopped parent still owns has stopped.
// A parent stop never waits for its children, but a deletion must not leave them behind.
func (s *subagentService) stopDelegateTree(ctx context.Context, parent string) error {
	rows, err := s.cancelParentDelegates(ctx, parent, nil)
	failures := make([]error, len(rows))
	var stops sync.WaitGroup
	for i := range rows {
		stops.Go(func() { failures[i] = s.stopDelegateBranch(ctx, &rows[i]) })
	}
	stops.Wait()
	return errors.Join(err, errors.Join(failures...))
}

func (s *subagentService) stopDelegateBranch(ctx context.Context, row *store.SessionSubagent) error {
	if err := s.stopParentDelegate(ctx, row); err != nil {
		return err
	}
	id := *row.ChildSessionID
	child, err := s.runtime.Snapshot(ctx, id)
	if err != nil && !errors.Is(err, ErrSessionNotFound) {
		return delegateInspectionError(id, err)
	}
	if child.Info != nil && child.Info.State != StateStopped {
		// Another owner keeps this child running.
		return nil
	}
	return s.stopDelegateTree(ctx, id)
}

func (s *subagentService) onParentStopped(ctx context.Context, parent string, current func() bool) error {
	rows, err := s.cancelParentDelegates(ctx, parent, current)
	for i := range rows {
		row := &rows[i]
		actor := stopActorForRequest(ctx, CauseUserRequested)
		s.launch(func() {
			base := withStopActor(context.WithoutCancel(s.ctx), actor)
			if stopErr := s.retireParentDelegate(base, row, current); stopErr != nil {
				s.logger.ErrorContext(
					base,
					"subagent.stop_child",
					"session_id",
					*row.ChildSessionID,
					"parent_session_id",
					parent,
					"error",
					stopErr,
				)
			}
		})
	}
	return err
}

func (s *subagentService) stopParentDelegate(ctx context.Context, row *store.SessionSubagent) error {
	id := *row.ChildSessionID
	child, err := s.runtime.Snapshot(ctx, id)
	if err != nil && !errors.Is(err, ErrSessionNotFound) {
		return delegateInspectionError(id, err)
	}
	settled := store.IsSubagentStatusTerminal(row.Status) && row.Status != store.SubagentStatusCanceled
	if child.Info == nil || child.Info.State == StateStopped {
		if err := s.cancelStoppedDelegateQuotaWaits(ctx, row, child.Info, settled); err != nil {
			return err
		}
		resuming := false
		if runtime, ok := s.runtime.(managerSubagentRuntime); ok {
			resuming = runtime.m.HasActiveResumeOrLive(id)
		}
		if !resuming {
			if settled {
				return s.OnParentStopped(ctx, id)
			}
			if child.Info != nil {
				return nil
			}
		}
	}
	if child.Info != nil && child.Info.Lineage != nil && child.Info.Lineage.AutoStopOnParent {
		if child.Info.Lineage.ParentSessionID != row.ParentSessionID {
			return nil
		}
		if runtime, ok := s.runtime.(managerSubagentRuntime); ok {
			_, err := runtime.m.StopIfParentStopped(ctx, id, "parent_stopped", nil)
			return err
		}
	} else if settled || (child.Info != nil && isSubagentLineage(child.Info.Lineage)) {
		owned, err := s.sideOwnsDelegate(ctx, row, child)
		if err != nil || !owned {
			return err
		}
	}
	return s.stopChildSession(ctx, id)
}

// cancelStoppedDelegateQuotaWaits ends the waits of a stopped child that its parent still owns.
func (s *subagentService) cancelStoppedDelegateQuotaWaits(
	ctx context.Context, row *store.SessionSubagent, info *Info, settled bool,
) error {
	if info == nil {
		return nil
	}
	autoStops := info.Lineage != nil && info.Lineage.AutoStopOnParent &&
		info.Lineage.ParentSessionID == row.ParentSessionID
	if settled && !autoStops {
		return nil
	}
	runtime, ok := s.runtime.(managerSubagentRuntime)
	if !ok || runtime.m.preservesQuotaWaitsForStop(ctx, CauseUserRequested, "") {
		return nil
	}
	if err := runtime.m.CancelStoppedSessionQuotaWaits(ctx, *row.ChildSessionID); err != nil {
		return fmt.Errorf("%w: %w", errDelegateQuotaWait, err)
	}
	return nil
}

func (s *subagentService) sideOwnsDelegate(
	ctx context.Context,
	row *store.SessionSubagent,
	child subagentSnapshot,
) (bool, error) {
	// Settled delegates can resume without updating the delivery row. Follow
	// only verified spawn edges, including through stopped intermediates.
	lineage := child.Info.Lineage
	if lineage == nil || lineage.ParentSessionID != row.ParentSessionID {
		return false, nil
	}
	seen := map[string]bool{*row.ChildSessionID: true}
	for isSubagentLineage(lineage) && lineage.Kind == store.LineageKindSpawn {
		id := lineage.ParentSessionID
		if id == "" || seen[id] {
			return false, nil
		}
		seen[id] = true
		parent, err := s.runtime.Snapshot(ctx, id)
		if err != nil {
			return false, delegateInspectionError(id, err)
		}
		if parent.Info == nil || parent.Info.WorkspaceID != child.Info.WorkspaceID ||
			parent.Info.ProfileID != child.Info.ProfileID {
			return false, nil
		}
		if isSideLineage(parent.Info.Lineage) {
			return true, nil
		}
		lineage = parent.Info.Lineage
	}
	return false, nil
}

func delegateInspectionError(id string, err error) error {
	if errors.Is(err, ErrSessionNotFound) || errors.Is(err, store.ErrSessionNotFound) {
		return nil
	}
	return fmt.Errorf("session: inspect delegate lineage at %q: %w", id, err)
}

func (s *subagentService) OnParentTurnInterrupted(ctx context.Context, parent, turn string) error {
	unlock := s.lock(parent)
	defer unlock()
	if err := s.interruptNative(ctx, parent, turn); err != nil {
		return err
	}
	wakes, err := s.parentWakes(ctx, parent)
	if err != nil {
		return err
	}
	protected, err := s.interruptSteerBatches(ctx, turn, wakes)
	if err != nil {
		return err
	}
	rows, err := s.parentRows(ctx, parent)
	if err != nil {
		return err
	}
	var disposeIDs []string
	for i := range rows {
		row := &rows[i]
		if row.ParentTurnID == turn && !protected[row.ID] {
			if row.Status == store.SubagentStatusQueued && s.hasQueuedStart(row.ID) {
				if err := s.finalizeCanceled(ctx, row); err != nil {
					return err
				}
			}
			disposeIDs = append(disposeIDs, row.ID)
		}
	}
	if len(disposeIDs) > 0 {
		if err := s.dispose(ctx, store.SubagentDisposeFilter{ParentSessionID: parent, IDs: disposeIDs}); err != nil {
			return err
		}
	}
	for _, wake := range wakes {
		current, rows, err := s.store.GetWake(ctx, wake.WakeMessageID)
		if err != nil {
			return err
		}
		if current.State != store.SubagentWakeStateOpen {
			continue
		}
		if len(rows) == 0 {
			if err := s.runtime.CancelWake(ctx, current); err != nil {
				return err
			}
			if _, err := s.settleWakeRows(ctx, current.WakeMessageID, true); err != nil {
				return err
			}
		} else if err := s.rewriteWake(ctx, current, rows); err != nil {
			return err
		}
	}
	return nil
}

func (s *subagentService) interruptSteerBatches(
	ctx context.Context,
	turn string,
	wakes []store.SessionSubagentWake,
) (map[string]bool, error) {
	// Accepted but unconfirmed steer batches must survive interruption, even if
	// their results were created in this turn. Other turn-owned work is disposed.
	protected := make(map[string]bool)
	for _, wake := range wakes {
		s.mu.Lock()
		target, tracked := s.steerTurns[wake.WakeMessageID]
		s.mu.Unlock()
		if !tracked || target != turn || wake.State != store.SubagentWakeStateDispatched {
			continue
		}
		rows, err := s.settleWakeRows(ctx, wake.WakeMessageID, true)
		if err != nil {
			return nil, err
		}
		for i := range rows {
			row := &rows[i]
			protected[row.ID] = true
			s.publish(ctx, row)
		}
	}
	return protected, nil
}

func (s *subagentService) finalizeCanceled(ctx context.Context, row *store.SessionSubagent) error {
	settled, changed, err := s.finalizeSubagentWithRetry(ctx, store.SubagentFinalize{
		ID: row.ID, Status: store.SubagentStatusCanceled,
		WorkState: store.SubagentWorkStateResultAvailable, SettledAt: s.now().UTC(),
	})
	if err != nil || !changed {
		return err
	}
	settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), subagentFinalizeBudget)
	defer cancel()
	s.cancelQueuedStart(row.ID)
	if s.deferSettledHookForFacts(settleCtx, &settled) {
		s.publish(settleCtx, &settled)
		s.runtime.PublishParent(settleCtx, settled.ParentSessionID)
	} else {
		s.publishTerminal(settleCtx, &settled)
	}
	s.logError(settleCtx, "cancel_parent_settle", s.settleParent(settleCtx, row.ParentSessionID))
	return nil
}

func (s *subagentService) cancelDescendants(ctx context.Context, parent string) error {
	unlock := s.lock(parent)
	rows, err := s.parentRows(ctx, parent)
	if err == nil {
		err = s.dispose(ctx, store.SubagentDisposeFilter{ParentSessionID: parent})
	}
	var children []string
	if err == nil {
		for i := range rows {
			row := &rows[i]
			if row.Origin != store.SubagentOriginDelegated {
				continue
			}
			if !store.IsSubagentStatusTerminal(row.Status) {
				if err = s.finalizeCanceled(ctx, row); err != nil {
					break
				}
			}
			if row.ChildSessionID != nil {
				children = append(children, *row.ChildSessionID)
			}
		}
	}
	unlock()
	if err != nil {
		return err
	}
	for _, child := range children {
		if err := s.cancelDescendants(ctx, child); err != nil {
			return err
		}
	}
	return nil
}
