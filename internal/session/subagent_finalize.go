package session

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/store"
)

func deriveSubagentWorkState(active bool, queued, live int) string {
	if active || queued > 0 {
		return store.SubagentWorkStateWorking
	}
	if live > 0 {
		return store.SubagentWorkStateWaitingForChildren
	}
	return store.SubagentWorkStateResultAvailable
}

func (s *subagentService) OnChildSettled(ctx context.Context, child string) error {
	// Deleting a child session settles it through the manager. That delete owns the
	// row's removal, so it must not finalize the row or dispatch its settled hook.
	if s.childSettlementSuppressed(child) {
		return nil
	}
	row, err := s.store.GetSubagentByChild(ctx, child)
	if errors.Is(err, store.ErrSubagentNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	row = s.observeSettledWorktree(ctx, row)
	unlock := s.lock(row.ParentSessionID)
	err = s.finalize(ctx, row)
	unlock()
	if err != nil {
		return err
	}
	return s.OnChildSettled(ctx, row.ParentSessionID)
}

//nolint:gocritic // Session-bound value row exceeded 512 bytes when labels were added.
func (s *subagentService) finalize(ctx context.Context, row store.SessionSubagent) error {
	current, err := s.store.GetSubagent(ctx, row.WorkspaceID, row.ID)
	if err != nil {
		return err
	}
	if current.WorktreeState().Cleanup == "pending" {
		return nil
	}
	if store.IsSubagentStatusTerminal(current.Status) {
		return s.refreshTerminalSubagent(ctx, row, current)
	}
	facts := row.WorktreeState().Facts
	row = current
	if row.Worktree != nil {
		wt := row.WorktreeState()
		wt.Facts = facts
		row.Worktree = &wt
	}
	child, err := s.runtime.Snapshot(ctx, *row.ChildSessionID)
	if err != nil {
		return err
	}
	if child.Delivering || child.Info.State == StateStopping || child.Info.State == StateStarting ||
		(child.Info.State == StateStopped && child.Info.StopReason == store.StopShutdown) {
		return nil
	}
	if row.PendingTask != nil && child.Info.State != StateStopped {
		return nil
	}
	summary, err := s.store.Summaries(ctx, []string{*row.ChildSessionID})
	if err != nil {
		return err
	}
	work := deriveSubagentWorkState(child.Active, child.Queued, summary[*row.ChildSessionID].Live)
	status := store.SubagentStatusRunning
	badge := BadgeForInfo(child.Info)
	if badge == BadgeWaitingForAuth || badge == BadgeWaitingForInput || badge == BadgeNeedsAttention {
		status = store.SubagentStatusWaiting
	}
	if work != store.SubagentWorkStateResultAvailable && child.Info.State != StateStopped {
		return s.updateSubagentWorkState(ctx, row, status, work)
	}
	return s.finalizeAvailable(ctx, row, child, badge)
}

//nolint:gocritic // Session-bound value row exceeded 512 bytes when labels were added.
func (s *subagentService) updateSubagentWorkState(
	ctx context.Context,
	row store.SessionSubagent,
	status, work string,
) error {
	updated, changed, err := s.store.UpdateSubagentState(ctx, row.ID, status, work, s.now().UTC())
	if err == nil && changed {
		s.publish(ctx, updated)
		if (row.Status == store.SubagentStatusWaiting) != (updated.Status == store.SubagentStatusWaiting) {
			s.runtime.PublishParent(ctx, row.ParentSessionID)
		}
	}
	return err
}

//nolint:gocritic // Session-bound value row exceeded 512 bytes when labels were added.
func (s *subagentService) refreshTerminalSubagent(
	ctx context.Context, observed, current store.SessionSubagent,
) error {
	current, err := s.persistTerminalWorktreeFacts(ctx, observed, current)
	if errors.Is(err, store.ErrSubagentNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.updateChildActivity(ctx, current)
}

//nolint:gocritic // Session-bound value row exceeded 512 bytes when labels were added.
func (s *subagentService) persistTerminalWorktreeFacts(
	ctx context.Context, row, current store.SessionSubagent,
) (store.SessionSubagent, error) {
	if row.WorktreeState().Facts.PRStatus != "" && current.WorktreeState().Facts.PRStatus == "" {
		settled, err := s.store.RecordSubagentWorktreeFacts(ctx, row)
		if err == nil {
			s.publish(ctx, settled)
			if _, deferred := s.awaitingFacts.LoadAndDelete(row.ID); deferred {
				s.dispatchSettledHook(settled)
			}
		}
		return settled, err
	}
	return current, nil
}

//nolint:gocritic // Session-bound value row exceeded 512 bytes when labels were added.
func (s *subagentService) finalizeAvailable(
	ctx context.Context,
	row store.SessionSubagent,
	child subagentSnapshot,
	badge Badge,
) error {
	status := store.SubagentStatusCompleted
	var failure *string
	if child.Info.Failure != nil {
		message := child.Info.Failure.Summary
		failure = &message
	}
	switch {
	case badge == BadgeFailed:
		status = store.SubagentStatusFailed
	case child.Info.State == StateStopped:
		if child.Info.StopReason == store.StopUserCanceled {
			status = store.SubagentStatusCanceled
		} else if child.Info.StopReason != store.StopCompleted {
			status = store.SubagentStatusInterrupted
		}
	}
	turn, err := s.runtime.Result(ctx, *row.ChildSessionID)
	if err != nil {
		return err
	}
	if status == store.SubagentStatusCompleted && turn.Error != "" {
		status = store.SubagentStatusFailed
		failure = &turn.Error
	}
	result := turn.Text
	runes := []rune(result)
	limit, err := s.resultLimit(ctx, row.WorkspaceID)
	if err != nil {
		return err
	}
	truncated := limit > 0 && len(runes) > limit
	if truncated {
		result = string(runes[:limit])
	}
	activity := store.SubagentChildActivityIdle
	if child.Info.State == StateStopped {
		activity = store.SubagentChildActivityStopped
	}
	settled, changed, err := s.store.FinalizeSubagent(
		ctx,
		store.SubagentFinalize{
			ID:              row.ID,
			WorktreeFacts:   subagentFinalFacts(&row),
			Status:          status,
			WorkState:       store.SubagentWorkStateResultAvailable,
			ChildActivity:   activity,
			Result:          &result,
			Error:           failure,
			ResultTruncated: truncated,
			SettledAt:       s.now().UTC(),
		},
	)
	if err != nil || !changed {
		return err
	}
	// Terminal publication precedes delivery transitions and happens only for the winning finalizer.
	s.publishTerminal(ctx, settled)
	if err := s.planDelivery(ctx, settled); err != nil {
		return err
	}
	return s.settleParent(ctx, row.ParentSessionID)
}

//nolint:gocritic // Session-bound value row exceeded 512 bytes when labels were added.
func (s *subagentService) settleParent(ctx context.Context, parent string) error {
	summaries, err := s.store.Summaries(ctx, []string{parent})
	if err != nil || summaries[parent].Live > 0 {
		return err
	}
	snap, err := s.runtime.Snapshot(ctx, parent)
	if errors.Is(err, ErrSessionNotFound) {
		return nil
	}
	if err != nil || snap.Active || snap.Info.State != StateActive {
		return err
	}
	wakes, err := s.parentWakes(ctx, parent)
	if err != nil {
		return err
	}
	for _, wake := range wakes {
		if wake.ParentSessionID == parent && wake.State == store.SubagentWakeStateDispatched {
			return nil
		}
	}
	return s.runtime.SettleParent(ctx, parent)
}

//nolint:gocritic // Session-bound value row exceeded 512 bytes when labels were added.
func (s *subagentService) observeSettledWorktree(ctx context.Context, row store.SessionSubagent) store.SessionSubagent {
	if s.worktrees == nil || row.WorktreeState().ID == "" || row.WorktreeState().Facts.PRStatus != "" {
		return row
	}
	if row.ChildSessionID == nil {
		if store.IsSubagentStatusTerminal(row.Status) && row.ChildActivity == store.SubagentChildActivityStopped {
			return s.observeSubagentWorktree(ctx, row)
		}
		return row
	}
	snap, err := s.runtime.Snapshot(ctx, *row.ChildSessionID)
	if err != nil || snap.Info == nil || snap.Delivering || snap.Active || snap.Queued > 0 ||
		snap.Info.State == StateStarting ||
		snap.Info.State == StateStopping {
		return row
	}
	if store.IsSubagentStatusTerminal(row.Status) && snap.Info.State != StateStopped {
		return row
	}
	if row.PendingTask != nil && snap.Info.State != StateStopped {
		return row
	}
	summary, err := s.store.Summaries(ctx, []string{*row.ChildSessionID})
	if err != nil || summary[*row.ChildSessionID].Live > 0 {
		return row
	}
	return s.observeSubagentWorktree(ctx, row)
}

//nolint:gocritic // Session-bound value row exceeded 512 bytes when labels were added.
func (s *subagentService) observeSubagentWorktree(
	ctx context.Context, row store.SessionSubagent,
) store.SessionSubagent {
	wt := row.WorktreeState()
	wt.Facts = s.worktrees.Observe(ctx, row.WorkspaceID, wt.ID, wt.BaseSHA)
	row.Worktree = &wt
	s.logger.InfoContext(
		ctx,
		"subagent.worktree_facts.observed",
		"subagent_id",
		row.ID,
		"worktree_id",
		row.WorktreeState().ID,
	)
	return row
}
func subagentFinalFacts(row *store.SessionSubagent) *store.SubagentWorktreeFacts {
	if row.Isolation != SubagentIsolationWorktree {
		return nil
	}
	if row.Worktree == nil {
		return nil
	}
	facts := row.Worktree.Facts
	return &facts
}
