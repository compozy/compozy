package session

import (
	"context"
	"strings"
	"time"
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

// scheduleQueuedInputReselect re-kicks a queue whose selection stopped at its bound. It keeps retrying with
// bounded backoff while selection still hits the bound (entries pending, session idle) and stops once a
// pass dispatches, finds nothing to start, or the manager shuts down. Any turn end or enqueue also kicks.
func (m *Manager) scheduleQueuedInputReselect(sessionID string) {
	m.startTrackedPromptTask(func() {
		ctx := m.fallbackLifecycleContext()
		for delay := queuedInputReselectDelay; ; delay = min(2*delay, queuedInputReselectMaxDelay) {
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			if !m.selectNextQueuedInputPrompt(ctx, sessionID) {
				return
			}
		}
	})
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
