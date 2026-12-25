package session

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
)

func (m *Manager) startNextQueuedInputPrompt(sessionID string) {
	m.startNextQueuedInputPromptWithContext(m.fallbackLifecycleContext(), sessionID)
}

func (m *Manager) startNextQueuedInputPromptWithContext(ctx context.Context, sessionID string) {
	// The queued input is durable and dispatch survives cancellation of its submitter.
	if m.inputQueue == nil {
		return
	}
	lifetime := m.fallbackLifecycleContext()
	if lease, ok := ctx.Value(moveAdmissionContextKey{}).(*moveAdmissionLease); ok {
		lifetime = context.WithValue(lifetime, moveAdmissionContextKey{}, lease)
	}
	if m.selectNextQueuedInputPrompt(lifetime, sessionID) {
		m.scheduleQueuedInputReselect(sessionID)
	}
}

// Exclude only blocked alarms and the wakes that wait for a provider reset from this selection. A
// later kick starts at the queue head again, so cancellation can release the original alarm unchanged.
// Without a ready input, retry asks for another selection. Wakes that wait for a reset need none,
// because the reset starts them.
func (m *Manager) selectUnblockedInput(
	ctx context.Context, session *Session, selected *store.SessionInputQueueEntry,
) (deferred []string, ready, retry bool) {
	_, limited := m.sessionProviderLimit(session)
	for limited && waitsForProviderReset(selected) ||
		selected.OwnerKind == store.SessionInputOwnerSynthetic &&
			m.earlyStopWakeBlocked(ctx, session.ID, selected.SyntheticPrompt) {
		deferred = append(deferred, selected.ID)
		next, found, err := m.inputQueue.PeekNext(ctx, session.ID, deferred...)
		if err != nil {
			m.sessionLogger(session).Warn("session: peek past deferred wake failed", "error", err)
			return deferred, false, true
		}
		if !found {
			return deferred, false, !limited || !m.awaitProviderReset(session)
		}
		*selected = next
	}
	return deferred, true, false
}

// scheduleQueuedInputReselect re-kicks a queue whose selection stopped at its bound. It keeps retrying with
// bounded backoff while selection still hits the bound (entries pending, session idle) and stops once a
// pass dispatches, finds nothing to start, or the manager shuts down. Any turn end or enqueue also kicks.
func (m *Manager) scheduleQueuedInputReselect(sessionID string) {
	m.startTrackedPromptTask(func() {
		ctx := m.fallbackLifecycleContext()
		for delay := queuedInputReselectDelay; ; delay = min(2*delay, queuedInputReselectMaxDelay) {
			if !waitForQueuedInputRetry(ctx, delay) || !m.selectNextQueuedInputPrompt(ctx, sessionID) {
				return
			}
		}
	})
}

// waitForQueuedInputRetry reports false when the manager shuts down before the delay ends.
func waitForQueuedInputRetry(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// queueStoreRetryable reports a queue failure that a later attempt can pass. The input is durable and its
// session is idle, so without another attempt nothing starts the input.
func queueStoreRetryable(ctx context.Context, err error) bool {
	return err != nil && ctx.Err() == nil && !errors.Is(err, store.ErrClosed) &&
		!errors.Is(err, store.ErrSessionNotFound) && !errors.Is(err, store.ErrSessionInputQueueEntryNotFound)
}

// releaseQueuedInput returns a claimed entry to the queue and reports whether the write landed. A failed
// write keeps the entry in dispatching, where no selection sees it, so the write repeats in the background.
func (m *Manager) releaseQueuedInput(session *Session, target, entryID string, attemptCount int) bool {
	ctx := m.fallbackLifecycleContext()
	err := m.inputQueue.Release(ctx, target, entryID)
	if err == nil {
		return true
	}
	retry := queueStoreRetryable(ctx, err)
	m.sessionLogger(session).Warn(
		"session: release queued input failed", "entry_id", entryID, "retry", retry, "error", err,
	)
	if retry {
		m.retryQueuedInputRelease(session, target, entryID, attemptCount)
	}
	return false
}

func (m *Manager) retryQueuedInputRelease(session *Session, target, entryID string, attemptCount int) {
	m.startTrackedPromptTask(func() {
		ctx := m.fallbackLifecycleContext()
		for delay := queuedInputSentRetryDelay; ; delay = min(2*delay, queuedInputSentRetryMaxDelay) {
			if !waitForQueuedInputRetry(ctx, delay) {
				return
			}
			err := m.releaseClaimedInput(ctx, target, entryID, attemptCount)
			if err == nil {
				m.startNextQueuedInputPrompt(target)
				return
			}
			if !queueStoreRetryable(ctx, err) {
				m.sessionLogger(session).Warn(
					"session: queued input release stopped; boot recovery settles it",
					"entry_id", entryID, "error", err,
				)
				return
			}
		}
	})
}

// releaseClaimedInput releases only the claim that attemptCount identifies. The first write can land
// without its answer, and then a later claim owns the entry.
func (m *Manager) releaseClaimedInput(ctx context.Context, target, entryID string, attemptCount int) error {
	entry, err := m.inputQueue.Get(ctx, target, entryID)
	if err != nil {
		return err
	}
	if entry.Status != store.SessionInputQueueStatusDispatching || entry.AttemptCount != attemptCount {
		return nil
	}
	return m.inputQueue.Release(ctx, target, entryID)
}

// Coalesce overlapping kicks through prompt setup, including synchronous turn-end callbacks.
func (m *Manager) selectNextQueuedInputPrompt(ctx context.Context, sessionID string) bool {
	sessionID = strings.TrimSpace(sessionID)
	m.mu.Lock()
	if _, running := m.queuedInputSelectors[sessionID]; running {
		m.queuedInputSelectors[sessionID] = true
		m.mu.Unlock()
		return false
	}
	if m.queuedInputSelectors == nil {
		m.queuedInputSelectors = make(map[string]bool)
	}
	m.queuedInputSelectors[sessionID] = false
	m.mu.Unlock()

	// The request boundary can recover a panic. Release our slot on unwind and
	// hand any joined kick to a fresh selector outside the manager lock.
	released := false
	defer func() {
		if released {
			return
		}
		m.mu.Lock()
		joined := m.queuedInputSelectors[sessionID]
		delete(m.queuedInputSelectors, sessionID)
		m.mu.Unlock()
		if joined {
			m.scheduleQueuedInputReselect(sessionID)
		}
	}()

	for attempt := 1; ; attempt++ {
		retry := m.tryStartNextQueuedInputPrompt(ctx, sessionID, attempt)
		m.mu.Lock()
		retry = retry || m.queuedInputSelectors[sessionID]
		if !retry || attempt == maxQueuedInputSelectAttempts {
			delete(m.queuedInputSelectors, sessionID)
			released = true
			m.mu.Unlock()
			return retry
		}
		m.queuedInputSelectors[sessionID] = false
		m.mu.Unlock()
	}
}
