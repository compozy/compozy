package session

import (
	"context"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/store"
)

// subagentRecoveredInterrupted is the terminal summary of a delegation the daemon never saw settle.
const subagentRecoveredInterrupted = "delegation interrupted"

func (s *subagentService) provisionIsolation(
	ctx context.Context,
	req SubagentRequest,
	parent *Info,
	row *store.SessionSubagent,
) error {
	if s.worktrees == nil {
		return &ErrSubagentIsolationFailed{Cause: statusUnavailable}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	pack, err := readFilePack(row)
	if err != nil {
		return err
	}
	if pack != nil && pack.Requested {
		req.BaseRef = pack.Commit
	}
	wt, err := s.worktrees.Provision(
		ctx,
		SubagentWorktreeRequest{
			FilePack:         pack,
			WorkspaceID:      row.WorkspaceID,
			ProfileID:        parent.ProfileID,
			SubagentID:       row.ID,
			Title:            row.Title,
			BaseRef:          req.BaseRef,
			CallerPath:       parent.Workspace,
			CallerWorktreeID: parent.WorktreeID,
		},
	)
	if wt.ID != "" {
		associateSubagentWorktree(row, wt)
		persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
		defer cancel()
		if associateErr := s.store.AssociateSubagentWorktree(persist, row); associateErr != nil {
			return errors.Join(err, associateErr)
		}
	}
	if err == nil && pack != nil && len(pack.Files) > 0 {
		err = s.installFiles(ctx, row.ID, wt, pack)
	}
	// The checkout can commit as cancellation reaches the provisioner.
	// Preserve its identity for rollback and never proceed to spawn.
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		s.logger.InfoContext(
			ctx,
			"subagent.isolation.created",
			"subagent_id",
			row.ID,
			"worktree_id",
			wt.ID,
			"workspace_id",
			row.WorkspaceID,
		)
	}
	return err
}

// compensateIsolation retains any admitted work and fails closed on uncertain evidence.
// The run_id lookup closes the crash window before association; the shared child
// identity closes the window between spawning a process and linking its row.
func (s *subagentService) compensateIsolation(
	ctx context.Context,
	row *store.SessionSubagent,
	child string,
) (retained bool, err error) {
	if s.worktrees == nil {
		return false, errors.New("session: worktree service unavailable")
	}
	// Keep the reservation itself retryable even when ownership lookup is temporarily unreadable.
	if err := s.store.SetSubagentWorktreeCleanup(ctx, row.ID, subagentCheckoutCleanupPending); err != nil {
		return false, err
	}
	if err := s.findIsolationWorktree(ctx, row); err != nil {
		return false, err
	}
	admitted, err := s.stopUnadmittedIsolationChild(ctx, row, child)
	if err != nil {
		return false, err
	}
	if admitted {
		return true, s.store.SetSubagentWorktreeCleanup(ctx, row.ID, "done")
	}
	return s.rollbackIsolatedWorktree(ctx, row)
}
func (s *subagentService) findIsolationWorktree(ctx context.Context, row *store.SessionSubagent) error {
	if row.WorktreeState().ID != "" {
		return nil
	}
	wt, err := s.worktrees.FindByRun(ctx, row.WorkspaceID, row.ID)
	if err != nil {
		return err
	}
	if wt == nil {
		return nil
	}
	associateSubagentWorktree(row, *wt)
	return s.store.AssociateSubagentWorktree(ctx, row)
}
func (s *subagentService) stopUnadmittedIsolationChild(
	ctx context.Context,
	row *store.SessionSubagent,
	child string,
) (bool, error) {
	if row.ChildSessionID != nil {
		child = *row.ChildSessionID
	}
	if child == "" {
		candidate := subagentChildSessionID(row.ParentSessionID, row.ID)
		snap, err := s.runtime.Snapshot(ctx, candidate)
		if err != nil && !errors.Is(err, ErrSessionNotFound) {
			return false, err
		}
		if err == nil && snap.Info != nil {
			child = candidate
		}
	}
	if child != "" {
		if row.ChildSessionID == nil && row.Status == store.SubagentStatusQueued {
			linked, err := s.store.LinkChild(ctx, row.ID, child, s.now().UTC())
			if err != nil {
				return false, err
			}
			*row = linked
		}
		row.ChildSessionID = new(child)
		admitted, err := s.hasIsolatedAdmission(ctx, row)
		if err != nil {
			return false, err
		}
		if admitted {
			return true, nil
		}
		if err := s.runtime.Stop(
			ctx,
			child,
		); err != nil && !errors.Is(err, ErrSessionNotActive) &&
			!errors.Is(err, ErrSessionNotFound) {
			return false, err
		}
		// Stop joins dispatch; evidence may have committed between the first read and stop.
		admitted, err = s.hasIsolatedAdmission(ctx, row)
		if err != nil {
			return false, err
		}
		if admitted {
			return true, nil
		}
	}

	return false, nil
}

func (s *subagentService) rollbackIsolatedWorktree(
	ctx context.Context,
	row *store.SessionSubagent,
) (retained bool, err error) {
	if row.WorktreeState().ID == "" {
		return false, s.store.SetSubagentWorktreeCleanup(ctx, row.ID, "done")
	}
	retained, err = s.worktrees.SafeRollback(
		ctx,
		row.WorkspaceID,
		row.WorktreeState().ID,
		row.ID,
		row.WorktreeState().BaseSHA,
	)
	if err != nil {
		s.logger.ErrorContext(
			ctx,
			"subagent.isolation.rollback_failed",
			"subagent_id",
			row.ID,
			"worktree_id",
			row.WorktreeState().ID,
			"error",
			err,
		)
		return false, err
	}
	if retained {
		s.logger.InfoContext(
			ctx,
			"subagent.isolation.rollback_skipped",
			"subagent_id",
			row.ID,
			"worktree_id",
			row.WorktreeState().ID,
			"reason",
			"worktree_retained",
		)
	}
	if err := s.store.SetSubagentWorktreeCleanup(ctx, row.ID, "done"); err != nil {
		return retained, err
	}
	return retained, nil
}

func (s *subagentService) hasIsolatedAdmission(ctx context.Context, row *store.SessionSubagent) (bool, error) {
	if row.ChildSessionID == nil {
		return false, nil
	}
	committed, err := s.store.HasSubagentCommittedAdmission(ctx, row.WorkspaceID, *row.ChildSessionID, row.ID)
	if err != nil || committed {
		return committed, err
	}
	return s.runtime.HasAdmission(ctx, row)
}

func (s *subagentService) failIsolatedDelegation(
	ctx context.Context,
	row *store.SessionSubagent,
	child string,
	cause error,
) (Subagent, error) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	// The compensation observes the checkout on its own copy, so the caller's
	// row keeps the identity and status it was called with.
	cleanupRow := *row
	retained, cleanupErr := s.compensateIsolation(cleanup, &cleanupRow, child)

	if !queuedStart(ctx, row) && cleanupRow.WorktreeState().ID == "" && cleanupRow.ChildSessionID == nil &&
		cleanupErr == nil {
		cleanupErr = s.store.DeleteReserved(cleanup, cleanupRow.ID)
		if cleanupErr == nil && row.FilesJSON != "" {
			s.removeFiles(cleanup, row.ID, true)
		}
	} else {
		summary := cause.Error()
		if retained {
			summary = "worktree_retained: " + summary
		}
		unlock := s.lock(cleanupRow.ParentSessionID)
		settled, changed, err := s.finalizeSubagentWithRetry(
			cleanup,
			store.SubagentFinalize{
				ID:        cleanupRow.ID,
				Status:    store.SubagentStatusFailed,
				WorkState: store.SubagentWorkStateResultAvailable,
				Error:     new(summary),
				SettledAt: s.now().UTC(),
			},
		)
		if err == nil && changed && !s.deletingDelivery(cleanupRow.ID) {
			// The retries may have spent the whole cleanup budget; publishing on a
			// dead context skips the parent catalog upsert.
			publishCtx, publishCancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
			s.publishTerminal(publishCtx, &settled)
			publishCancel()
		}
		unlock()
		cleanupErr = errors.Join(cleanupErr, err)
	}
	// Failed calls stop their child even when admitted work requires retaining its checkout.
	if retained && cleanupRow.ChildSessionID != nil {
		// The terminal write above may have consumed the cleanup budget on retries.
		stopCtx, stopCancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
		defer stopCancel()
		stopErr := s.runtime.Stop(stopCtx, *cleanupRow.ChildSessionID)
		if !errors.Is(stopErr, ErrSessionNotActive) && !errors.Is(stopErr, ErrSessionNotFound) {
			cleanupErr = errors.Join(cleanupErr, stopErr)
		}
	}
	public := cause
	if isolation, ok := errors.AsType[*ErrSubagentIsolationFailed](cause); ok {
		public = &SubagentError{Code: "isolation_failed", Message: isolation.Error(), Err: cause}
	}
	s.mu.Lock()
	if flight := s.flights[row.ID]; flight != nil {
		flight.err = public
	}
	s.mu.Unlock()
	s.logger.ErrorContext(
		cleanup,
		"subagent.isolation.failed",
		"subagent_id",
		row.ID,
		"workspace_id",
		row.WorkspaceID,
		"error",
		subagentLogCause(public),
	)
	return Subagent{}, errors.Join(public, cleanupErr)
}

func (s *subagentService) recoverIsolation(ctx context.Context, row *store.SessionSubagent) error {
	retained, err := s.compensateIsolation(ctx, row, "")
	if err != nil {
		return err
	}
	if retained && row.ChildSessionID != nil {
		admitted, err := s.hasIsolatedAdmission(ctx, row)
		if err != nil {
			return err
		}
		if admitted {
			if _, err := s.store.LinkChild(ctx, row.ID, *row.ChildSessionID, s.now().UTC()); err != nil {
				return err
			}
			return s.recoverChild(ctx, row)
		}
	}
	summary := subagentRecoveredInterrupted
	if retained {
		summary = "worktree_retained"
	}
	return s.settleRecoveredIsolation(ctx, row, summary)
}

// markWorktreeCleanupPending makes the checkout discoverable by
// recoverIsolationCleanup, which only selects rows marked pending. It owns a
// bounded context because the recovery context may already be expiring.
func (s *subagentService) markWorktreeCleanupPending(ctx context.Context, id string) error {
	markCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	return s.store.SetSubagentWorktreeCleanup(markCtx, id, subagentCheckoutCleanupPending)
}

// settleRecoveredIsolation is the shared tail of boot recovery and of the
// orphaned fallback: settle the row and wake the parent through an ordinary
// wake. It never touches the checkout, so a failed rollback can settle the row
// while the worktree cleanup keeps retrying from disk. The post-write tail owns
// a bounded context because the finalize retries may have spent the caller's.
func (s *subagentService) settleRecoveredIsolation(
	ctx context.Context,
	row *store.SessionSubagent,
	summary string,
) error {
	unlock := s.lock(row.ParentSessionID)
	defer unlock()
	failed, changed, err := s.finalizeSubagentWithRetry(
		ctx,
		store.SubagentFinalize{
			ID:        row.ID,
			Status:    store.SubagentStatusFailed,
			Error:     new(summary),
			SettledAt: s.now().UTC(),
		},
	)
	if err != nil {
		return err
	}
	// The retry may outlive the caller: publishing, upgrading and planning on a
	// dead context would drop the parent wake after the row is already terminal.
	tailCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	if changed {
		s.publishTerminal(tailCtx, &failed)
	}
	if failed.WakePolicy != store.SubagentWakePolicyAlways {
		failed, err = s.store.UpgradeWakePolicy(tailCtx, row.ID)
		if err != nil {
			return err
		}
	}
	return s.planDelivery(tailCtx, &failed)
}
func (s *subagentService) recoverIsolationCleanup(ctx context.Context) error {
	rows, err := s.store.ListSubagentWorktreeCleanupPending(ctx)
	if err != nil {
		return err
	}
	for i := range rows {
		row := &rows[i]
		if !store.IsSubagentStatusTerminal(row.Status) || s.inFlight(row.ID) {
			continue
		}
		if _, err := s.compensateIsolation(ctx, row, ""); err != nil {
			s.recoveryResult(ctx, row.ID, "worktree_cleanup", fmt.Errorf("retry rollback: %w", err))
		}
	}
	return nil
}
