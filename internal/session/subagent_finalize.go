package session

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
)

const subagentCheckoutCleanupPending = "pending"

// Worktree observation can take 30 seconds before each result read.
const defaultSubagentSettlementBudget = time.Minute

func deriveSubagentWorkState(active bool, queued, live int) string {
	if active || queued > 0 {
		return store.SubagentWorkStateWorking
	}
	if live > 0 {
		return store.SubagentWorkStateWaitingForChildren
	}
	return store.SubagentWorkStateResultAvailable
}

// childSettlementReporter lets the stop path distinguish completed settlement
// from an intentional deferral (delete suppression, delivery fence, or pending
// cleanup) without expanding the exported SubagentService interface.
type childSettlementReporter interface {
	onChildSettled(ctx context.Context, child string) (settled bool, err error)
}

var _ childSettlementReporter = (*subagentService)(nil)

func (s *subagentService) OnChildSettled(ctx context.Context, child string) error {
	_, err := s.onChildSettled(ctx, child)
	return err
}

func (s *subagentService) requireStoppedChildResult(ctx context.Context, child string) error {
	row, err := s.store.GetSubagentByChild(ctx, child)
	if errors.Is(err, store.ErrSubagentNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("session: read stopped child %q for settlement: %w", child, err)
	}
	if store.IsSubagentStatusTerminal(row.Status) {
		return nil
	}
	return fmt.Errorf(
		"session: stopped child %q has pending settlement in state %s: %w",
		child,
		row.Status,
		ErrRecoveryPersistence,
	)
}

func (s *subagentService) onChildSettled(ctx context.Context, child string) (bool, error) {
	return s.settleChildAndParents(ctx, child, false)
}

// settleChildAndParents settles the delegate of child and then each parent above it. quotaCanceled reports that
// a person ended the quota wait of child.
func (s *subagentService) settleChildAndParents(
	ctx context.Context, child string, quotaCanceled bool,
) (bool, error) {
	settled, parent, err := s.settleChild(ctx, child, quotaCanceled)
	if err != nil {
		return false, err
	}
	if parent == "" {
		return settled, nil
	}
	parentSettled, err := s.onChildSettled(ctx, parent)
	if err != nil {
		return false, err
	}
	return settled && parentSettled, nil
}

func (s *subagentService) settleChild(
	ctx context.Context, child string, quotaCanceled bool,
) (bool, string, error) {
	// Deleting a child session settles it through the manager. That delete owns the
	// row's removal, so it must not finalize the row or dispatch its settled hook.
	if s.childSettlementSuppressed(child) {
		return false, "", nil
	}
	budget := s.settlementBudget
	if budget <= 0 {
		budget = defaultSubagentSettlementBudget
	}
	observed, err := s.observeChildForSettlement(ctx, child, budget)
	if err != nil || observed == nil {
		return err == nil, "", err
	}
	unlock, err := s.lockContext(ctx, observed.ParentSessionID)
	if err != nil {
		return false, "", fmt.Errorf(
			"session: lock parent %q for subagent settlement: %w",
			observed.ParentSessionID,
			err,
		)
	}
	defer unlock()
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	settled, err := s.finalize(ctx, observed, quotaCanceled)
	return settled, observed.ParentSessionID, err
}

func (s *subagentService) observeChildForSettlement(
	ctx context.Context,
	child string,
	budget time.Duration,
) (*store.SessionSubagent, error) {
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	row, err := s.store.GetSubagentByChild(ctx, child)
	if errors.Is(err, store.ErrSubagentNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return s.observeSettledWorktree(ctx, &row), nil
}

func (s *subagentService) finalize(
	ctx context.Context, row *store.SessionSubagent, quotaCanceled bool,
) (bool, error) {
	current, err := s.store.GetSubagent(ctx, row.WorkspaceID, row.ID)
	if err != nil {
		return false, err
	}
	if current.WorktreeState().Cleanup == subagentCheckoutCleanupPending {
		return false, nil
	}
	if store.IsSubagentStatusTerminal(current.Status) {
		return true, s.refreshTerminalSubagent(ctx, row, &current)
	}
	facts := row.WorktreeState().Facts
	row = &current
	if row.Worktree != nil {
		wt := row.WorktreeState()
		wt.Facts = facts
		row.Worktree = &wt
	}
	child, err := s.runtime.Snapshot(ctx, *row.ChildSessionID)
	if err != nil {
		return false, err
	}
	if child.inTransition(quotaCanceled) {
		return false, nil
	}
	if child.quotaWaitErr != nil || child.WaitingForQuota {
		return false, s.holdSubagentForQuota(ctx, row, child.quotaWaitErr, quotaCanceled)
	}
	if row.PendingTask != nil && child.Info.State != StateStopped {
		return false, nil
	}
	summary, err := s.store.Summaries(ctx, []string{*row.ChildSessionID})
	if err != nil {
		return false, err
	}
	work := deriveSubagentWorkState(child.Active, child.Queued, summary[*row.ChildSessionID].Live)
	status := store.SubagentStatusRunning
	badge := BadgeForInfo(child.Info)
	if badge == BadgeWaitingForAuth || badge == BadgeWaitingForInput || badge == BadgeNeedsAttention {
		status = store.SubagentStatusWaiting
	}
	// A message that a stopped child still holds runs when the child opens again, and its turn gives the result.
	open := child.Info.State != StateStopped || (quotaCanceled && child.Queued > 0)
	if work != store.SubagentWorkStateResultAvailable && open {
		return false, s.updateSubagentWorkState(ctx, row, status, work)
	}
	return true, s.finalizeAvailable(ctx, row, child, badge)
}

// inTransition reports a child whose next state decides the result of its delegate. A daemon stop is a
// transition because the next start opens the child again. It does not after a person ended its quota wait.
func (c *subagentSnapshot) inTransition(quotaCanceled bool) bool {
	switch c.Info.State {
	case StateStopping, StateStarting:
		return true
	case StateStopped:
		return c.Delivering || (c.Info.StopReason == store.StopShutdown && !quotaCanceled)
	default:
		return c.Delivering
	}
}

// holdSubagentForQuota keeps a delegate open while its child waits for quota or while that wait cannot be read.
func (s *subagentService) holdSubagentForQuota(
	ctx context.Context, row *store.SessionSubagent, readErr error, quotaCanceled bool,
) error {
	if readErr == nil {
		return s.updateSubagentWorkState(ctx, row, store.SubagentStatusWaiting, store.SubagentWorkStateWorking)
	}
	s.retryChildQuotaSettlement(*row.ChildSessionID, quotaCanceled)
	return childQuotaReadError(*row.ChildSessionID, readErr)
}

func (s *subagentService) updateSubagentWorkState(
	ctx context.Context,
	row *store.SessionSubagent,
	status, work string,
) error {
	updated, changed, err := s.store.UpdateSubagentState(ctx, row.ID, status, work, s.now().UTC())
	if err == nil && changed {
		s.publish(ctx, &updated)
		if (row.Status == store.SubagentStatusWaiting) != (updated.Status == store.SubagentStatusWaiting) {
			s.runtime.PublishParent(ctx, row.ParentSessionID)
		}
	}
	return err
}

func (s *subagentService) refreshTerminalSubagent(
	ctx context.Context, observed, current *store.SessionSubagent,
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

func (s *subagentService) persistTerminalWorktreeFacts(
	ctx context.Context, row, current *store.SessionSubagent,
) (*store.SessionSubagent, error) {
	if row.WorktreeState().Facts.PRStatus != "" && current.WorktreeState().Facts.PRStatus == "" {
		settled, err := s.store.RecordSubagentWorktreeFacts(ctx, row)
		if err == nil {
			s.publish(ctx, &settled)
			if _, deferred := s.awaitingFacts.LoadAndDelete(row.ID); deferred {
				s.dispatchSettledHook(&settled)
			}
		}
		return &settled, err
	}
	return current, nil
}

func (s *subagentService) finalizeAvailable(
	ctx context.Context,
	row *store.SessionSubagent,
	child subagentSnapshot,
	badge Badge,
) error {
	status, failure := childSettledStatus(child.Info, badge)
	turn, err := s.runtime.Result(ctx, *row.ChildSessionID)
	if err != nil {
		return err
	}
	if status == store.SubagentStatusCompleted && turn.Error != "" {
		status = store.SubagentStatusFailed
		failure = &turn.Error
	}
	if status == store.SubagentStatusCompleted {
		if status, err = s.quotaStoppedStatus(ctx, *row.ChildSessionID, &turn); err != nil {
			return err
		}
	}
	limit, err := s.resultLimit(ctx, row.WorkspaceID)
	if err != nil {
		return err
	}
	result, truncated := LimitSubagentResult(turn.Text, limit)
	activity := store.SubagentChildActivityIdle
	if child.Info.State == StateStopped {
		activity = store.SubagentChildActivityStopped
	}
	settledAt := s.now().UTC()
	settled, changed, err := s.finalizeSubagentWithRetry(
		ctx,
		store.SubagentFinalize{
			ID:              row.ID,
			WorktreeFacts:   subagentFinalFacts(row),
			FileReturnJSON:  s.collectFiles(ctx, row, settledAt),
			Status:          status,
			WorkState:       store.SubagentWorkStateResultAvailable,
			ChildActivity:   activity,
			Result:          &result,
			Error:           failure,
			ResultTruncated: truncated,
			SettledAt:       settledAt,
		},
	)
	if err != nil || !changed {
		return err
	}
	// The committed result still needs its route when the write outlived the caller.
	settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), subagentFinalizeBudget)
	defer cancel()
	// Terminal publication precedes delivery transitions and happens only for the winning finalizer.
	s.publishTerminal(settleCtx, &settled)
	if settled.Origin == store.SubagentOriginDelegated {
		if release := s.completedRelease(*row.ChildSessionID, settled.Status, child.Info, &turn); release != nil {
			release()
		}
	}
	if err := s.planDelivery(settleCtx, &settled); err != nil {
		return err
	}
	return s.settleParent(settleCtx, row.ParentSessionID)
}

// Capture the observed turn and runtime before settlement. Only the winning writer schedules release.
func (s *subagentService) completedRelease(id, status string, info *Info, turn *subagentTurnResult) func() {
	if status != store.SubagentStatusCompleted || info.State != StateActive || !turn.Completed || turn.TurnID == "" {
		return nil
	}
	turnID, generation := turn.TurnID, info.RuntimeGeneration
	return func() {
		s.launch(func() {
			s.logError(s.ctx, "release_completed", s.runtime.ReleaseCompleted(s.ctx, id, turnID, generation))
		})
	}
}

// childSettledStatus returns the status and the failure that the state of the child session gives its delegate.
func childSettledStatus(child *Info, badge Badge) (string, *string) {
	var failure *string
	if child.Failure != nil {
		message := child.Failure.Summary
		failure = &message
	}
	switch {
	case badge == BadgeFailed:
		return store.SubagentStatusFailed, failure
	case child.State != StateStopped || child.StopReason == store.StopCompleted:
		return store.SubagentStatusCompleted, failure
	case child.StopReason == store.StopUserCanceled:
		return store.SubagentStatusCanceled, failure
	default:
		return store.SubagentStatusInterrupted, failure
	}
}

func LimitSubagentResult(text string, limit int) (string, bool) {
	if limit <= 0 || len(text) <= limit {
		return text, false
	}
	for offset := range text {
		if limit == 0 {
			return strings.Clone(text[:offset]), true
		}
		limit--
	}
	return text, false
}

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

func (s *subagentService) observeSettledWorktree(
	ctx context.Context,
	row *store.SessionSubagent,
) *store.SessionSubagent {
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
	if err != nil || subagentChildBusyForWorktreeObserve(snap, row) {
		return row
	}
	summary, err := s.store.Summaries(ctx, []string{*row.ChildSessionID})
	if err != nil || summary[*row.ChildSessionID].Live > 0 {
		return row
	}
	return s.observeSubagentWorktree(ctx, row)
}

func subagentChildBusyForWorktreeObserve(snap subagentSnapshot, row *store.SessionSubagent) bool {
	if snap.Info == nil || snap.Delivering || snap.WaitingForQuota || snap.quotaWaitErr != nil ||
		snap.Active || snap.Queued > 0 {
		return true
	}
	if snap.Info.State == StateStarting || snap.Info.State == StateStopping {
		return true
	}
	if (store.IsSubagentStatusTerminal(row.Status) || row.PendingTask != nil) && snap.Info.State != StateStopped {
		return true
	}
	return false
}

func (s *subagentService) observeSubagentWorktree(
	ctx context.Context, row *store.SessionSubagent,
) *store.SessionSubagent {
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
