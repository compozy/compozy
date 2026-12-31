package session

import (
	"context"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/store"
)

// settleCanceledQuotaWait gives the parent of a child its result after a person ended the quota wait of the
// child. No other transition settles an idle or stopped child. A queued message keeps the delegate open,
// because the turn of that message settles it.
func (m *Manager) settleCanceledQuotaWait(ctx context.Context, child string) {
	service, ok := m.subagentService().(*subagentService)
	if !ok {
		return
	}
	// The wait is gone, so a client that disconnects must not lose the settlement.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultLifecycleTimeout)
	defer cancel()
	m.logSubagentError("quota_wait_canceled", child, nil, service.onQuotaWaitCanceled(ctx, child))
}

// onQuotaWaitCanceled settles child. The canceled row does not come back, so a second cancellation cannot
// repair a failed settlement. A failure thus gets one more attempt after the state of the child is readable.
func (s *subagentService) onQuotaWaitCanceled(ctx context.Context, child string) error {
	settle := func(ctx context.Context) error {
		_, err := s.settleChildAndParents(ctx, child, true)
		return err
	}
	err := settle(ctx)
	if err != nil {
		s.retryAfterChildQuotaRead("cancel", child, func(ctx context.Context, _ *store.SessionSubagent) error {
			return settle(ctx)
		})
	}
	return err
}

// quotaCanceledStatus returns the status of a delegate without an error after a person ended the quota wait of
// its child. A turn that CompozyOS stopped for quota records no error, and its work is not complete. The answer
// of a message that ran after the wait still completes the delegate.
func (s *subagentService) quotaCanceledStatus(
	ctx context.Context, child string, turn *subagentTurnResult,
) (string, error) {
	// A turn that gave its answer before the stop keeps a canceled wait row too.
	if turn.Completed && turn.Text != "" {
		return store.SubagentStatusCompleted, nil
	}
	stopped, err := s.runtime.StoppedForQuota(ctx, child, turn.TurnID)
	if err != nil {
		return "", fmt.Errorf("session: read quota wait of turn %q of subagent child %q: %w", turn.TurnID, child, err)
	}
	if stopped {
		return store.SubagentStatusCanceled, nil
	}
	return store.SubagentStatusCompleted, nil
}

// StoppedForQuota reads the wait row that names turn as its source. The canceled row stays in the queue store.
func (r managerSubagentRuntime) StoppedForQuota(ctx context.Context, child, turn string) (bool, error) {
	return r.m.hasQuotaWaitForSourceTurn(ctx, child, turn)
}

func childQuotaReadError(child string, err error) error {
	return fmt.Errorf("session: read quota wait of subagent child %q: %w", child, err)
}

// retryAfterChildQuotaRead repeats the quota wait read of a child with a bounded delay and then runs act
// with the current row. Without it, a child whose wait could not be read stays open and its parent gets
// no result until the next boot. One retry runs for each child and operation.
func (s *subagentService) retryAfterChildQuotaRead(
	operation, child string, act func(context.Context, *store.SessionSubagent) error,
) {
	key := operation + "\x00" + child
	s.mu.Lock()
	if s.childQuotaRetries[key] {
		s.mu.Unlock()
		return
	}
	if s.childQuotaRetries == nil {
		s.childQuotaRetries = make(map[string]bool)
	}
	s.childQuotaRetries[key] = true
	s.mu.Unlock()
	s.launch(func() {
		row, ready := s.awaitChildQuotaRead(child)
		// Release the guard first, so that act can start another retry.
		s.mu.Lock()
		delete(s.childQuotaRetries, key)
		s.mu.Unlock()
		if ready {
			s.logError(s.ctx, "child_quota_"+operation, act(s.ctx, row))
		}
	})
}

// awaitChildQuotaRead returns the row of child after its quota wait is readable. It reports false when the
// service stops or when nothing is left to settle.
func (s *subagentService) awaitChildQuotaRead(child string) (*store.SessionSubagent, bool) {
	for delay := s.recoveryRetryDelay; ; delay = min(2*delay, subagentWakeMaxRetryDelay) {
		if !waitForQueuedInputRetry(s.ctx, delay) {
			return nil, false
		}
		row, err := s.store.GetSubagentByChild(s.ctx, child)
		if errors.Is(err, store.ErrSubagentNotFound) {
			return nil, false
		}
		if err != nil {
			continue
		}
		if store.IsSubagentStatusTerminal(row.Status) {
			return nil, false
		}
		snap, err := s.runtime.Snapshot(s.ctx, child)
		if errors.Is(err, ErrSessionNotFound) {
			return nil, false
		}
		if err == nil && snap.quotaWaitErr == nil {
			return &row, true
		}
	}
}
