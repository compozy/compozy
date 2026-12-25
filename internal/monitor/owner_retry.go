package monitor

import (
	"context"
	"sync"
	"time"
)

// Transient owner-resume failures (a store read, a provider hiccup) are retried with backoff for as
// long as the monitor itself would have lived (at least deliveryRetryWindow), so an outage at boot
// does not drop a wake; only then is the monitor recorded as interrupted.
const (
	ownerResumeBackoff    = 2 * time.Second
	ownerResumeBackoffMax = 30 * time.Second
	// ownerResumeConcurrency bounds the retries of all owners together, because each one can start a
	// provider process. The first pass has the same bound in the session restart pool.
	ownerResumeConcurrency = 4
)

// ownerAttempts serializes the resume retries of one owner across all its monitors.
type ownerAttempts struct {
	gate chan struct{}

	mu      sync.Mutex
	count   int
	binding string
	err     error
}

func newOwnerAttempts() *ownerAttempts {
	return &ownerAttempts{gate: make(chan struct{}, 1)}
}

func (a *ownerAttempts) finished() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.count
}

// since returns the result of an attempt with the same binding that finished after seen.
func (a *ownerAttempts) since(seen int, binding string) (done bool, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.count != seen && a.binding == binding, a.err
}

func (a *ownerAttempts) record(binding string, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.count++
	a.binding, a.err = binding, err
}

func (s *Service) retryOwnerResume(ctx context.Context, item *entry, attempts *ownerAttempts) {
	// The window is anchored on the first persisted failure, so restarts cannot extend it.
	s.mu.Lock()
	horizon := item.state.DeadlineAt
	if floor := item.ownerCheckFailedAt.Add(deliveryRetryWindow); floor.After(horizon) {
		horizon = floor
	}
	s.mu.Unlock()
	backoff := ownerResumeBackoff
	for s.now().Before(horizon) {
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		backoff = min(backoff*2, ownerResumeBackoffMax)
		attempted, err := s.attemptOwnerResume(ctx, item, attempts)
		if !attempted || ctx.Err() != nil {
			return
		}
		if s.applyOwnerOutcome(item, err) {
			s.notify(item.state.SessionID)
			return
		}
	}
	s.closeRecovered(item, StatusInterrupted, ReasonOwnerPrefix+"resume_failed")
	s.notify(item.state.SessionID)
}

// attemptOwnerResume runs one attempt at a time for each owner. A monitor that waited for an attempt
// takes its result, because a second start would only add load. The attempt has the lifetime of the
// service: a resume can start a provider, whose own stage limits decide how long that may take, and a
// canceled monitor must not stop a start that its owner still needs. It reports false when ctx ended first.
func (s *Service) attemptOwnerResume(
	ctx context.Context, item *entry, attempts *ownerAttempts,
) (attempted bool, err error) {
	seen := attempts.finished()
	select {
	case <-ctx.Done():
		return false, nil
	case attempts.gate <- struct{}{}:
	}
	defer func() { <-attempts.gate }()
	if done, result := attempts.since(seen, item.binding); done {
		return true, result
	}
	select {
	case <-ctx.Done():
		return false, nil
	case s.ownerResumes <- struct{}{}:
	}
	defer func() { <-s.ownerResumes }()
	if ctx.Err() != nil {
		return false, nil
	}
	err = s.owners.Resume(s.ctx, item.state.SessionID, item.binding)
	attempts.record(item.binding, err)
	return true, err
}
