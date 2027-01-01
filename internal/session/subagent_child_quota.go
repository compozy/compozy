package session

import (
	"context"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/store"
)

// A fast replay can finish while its receipt still shows a pending wait. The last of the receipt
// and the permit release must let an idle child settle with the answer of the replay.
func (m *Manager) refreshQuotaReplay(child *Session) {
	ctx := m.fallbackLifecycleContext()
	m.refreshQuotaWaitSession(ctx, child)
	info, active := child.LiveInfo()
	if !active || !isSubagentLineage(info.Lineage) || info.Prompting || info.QuotaWait.IsActiveWait() {
		return
	}
	if service := m.subagentService(); service != nil {
		m.logSubagentError("quota_replay", child.ID, nil, service.OnChildSettled(ctx, child.ID))
	}
}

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
	_, err := s.settleChildAndParents(ctx, child, true)
	if err != nil {
		s.retryChildQuotaSettlement(child, true)
	}
	return err
}

// retryChildQuotaSettlement settles child after its quota wait is readable. An ordinary settlement and a canceled
// wait share one retry, so that an ordinary retry cannot settle a child that the canceled wait keeps open.
func (s *subagentService) retryChildQuotaSettlement(child string, quotaCanceled bool) {
	s.retryAfterChildQuotaRead("settle", child, quotaCanceled,
		func(ctx context.Context, _ *store.SessionSubagent, quotaCanceled bool) error {
			_, err := s.settleChildAndParents(ctx, child, quotaCanceled)
			return err
		})
}

// quotaStoppedStatus returns the status of a delegate without an error. A turn that CompozyOS stopped for quota
// records no error, and its work is not complete. The stored wait row decides, because each settlement of the
// child must give the same status. A message that ran after the wait has a different turn.
func (s *subagentService) quotaStoppedStatus(
	ctx context.Context, child string, turn *subagentTurnResult,
) (string, error) {
	if turn.Completed && turn.Text != "" {
		return store.SubagentStatusCompleted, nil
	}
	stopped, err := s.runtime.StoppedForQuota(ctx, child, turn)
	if err != nil {
		return "", fmt.Errorf("session: read quota wait of turn %q of subagent child %q: %w", turn.TurnID, child, err)
	}
	if stopped {
		return store.SubagentStatusCanceled, nil
	}
	return store.SubagentStatusCompleted, nil
}

// StoppedForQuota reads the wait row that names turn as its source. The canceled row stays in the queue store.
// A turn that gave its result before the stop keeps a canceled row too.
func (r managerSubagentRuntime) StoppedForQuota(
	ctx context.Context, child string, turn *subagentTurnResult,
) (bool, error) {
	found, err := r.m.hasQuotaWaitForSourceTurn(ctx, child, turn.TurnID)
	if err != nil || !found || !turn.Completed {
		return found, err
	}
	output, err := turnHasOutput(turn.TurnID, r.m.turnEvents(ctx, child))
	return err == nil && !output, err
}

func childQuotaReadError(child string, err error) error {
	return fmt.Errorf("session: read quota wait of subagent child %q: %w", child, err)
}

// retryAfterChildQuotaRead repeats the quota wait read of a child with a bounded delay and then runs act
// with the current row. Without it, a child whose wait could not be read stays open and its parent gets
// no result until the next boot. One retry runs for each child and operation. act receives true if one of its
// requests came from a person who ended the wait.
func (s *subagentService) retryAfterChildQuotaRead(
	operation, child string, quotaCanceled bool,
	act func(ctx context.Context, row *store.SessionSubagent, quotaCanceled bool) error,
) {
	key := operation + "\x00" + child
	s.mu.Lock()
	if canceled, pending := s.childQuotaRetries[key]; pending {
		s.childQuotaRetries[key] = canceled || quotaCanceled
		s.mu.Unlock()
		return
	}
	if s.childQuotaRetries == nil {
		s.childQuotaRetries = make(map[string]bool)
	}
	s.childQuotaRetries[key] = quotaCanceled
	s.mu.Unlock()
	s.launch(func() {
		row, ready := s.awaitChildQuotaRead(child)
		// Release the guard first, so that act can start another retry.
		s.mu.Lock()
		canceled := s.childQuotaRetries[key]
		delete(s.childQuotaRetries, key)
		s.mu.Unlock()
		if ready {
			s.logError(s.ctx, "child_quota_"+operation, act(s.ctx, row, canceled))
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
