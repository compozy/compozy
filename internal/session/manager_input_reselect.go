package session

import (
	"context"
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

// selectNextQueuedInputPrompt reports whether selection stopped at its bound with the queue still
// changing under it.
func (m *Manager) selectNextQueuedInputPrompt(ctx context.Context, sessionID string) bool {
	for attempt := 1; attempt <= maxQueuedInputSelectAttempts; attempt++ {
		if !m.tryStartNextQueuedInputPrompt(ctx, sessionID, attempt) {
			return false
		}
	}
	return true
}
