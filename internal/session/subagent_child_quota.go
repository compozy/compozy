package session

import (
	"context"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/store"
)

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
