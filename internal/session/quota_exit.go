package session

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/compozy/compozy/internal/store"
)

type quotaReopenTracker struct {
	mu     sync.Mutex
	active map[string]bool
}

func (t *quotaReopenTracker) mark(sessionID string) {
	if strings.TrimSpace(sessionID) == "" {
		return
	}
	t.mu.Lock()
	if t.active == nil {
		t.active = make(map[string]bool)
	}
	t.active[sessionID] = true
	t.mu.Unlock()
}

func (t *quotaReopenTracker) clear(sessionID string) {
	if strings.TrimSpace(sessionID) == "" {
		return
	}
	t.mu.Lock()
	delete(t.active, sessionID)
	t.mu.Unlock()
}

func (t *quotaReopenTracker) take(sessionID string) bool {
	if strings.TrimSpace(sessionID) == "" {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.active[sessionID] {
		return false
	}
	delete(t.active, sessionID)
	return true
}

func isUnrequestedProcessExit(session *Session) bool {
	if session == nil {
		return false
	}
	session.mu.RLock()
	cause := session.stopCause
	initiated := session.stopInitiated
	shutdownExit := session.daemonShutdownExit
	session.mu.RUnlock()
	if shutdownExit || initiated {
		return false
	}
	switch cause {
	case CauseProcessExited, CauseCompleted, CauseNone:
		return true
	default:
		return false
	}
}

func claimQuotaWaitExitReconcile(session *Session) bool {
	if session == nil {
		return false
	}
	session.mu.Lock()
	defer session.mu.Unlock()
	if session.quotaWaitExitReconciled {
		return false
	}
	session.quotaWaitExitReconciled = true
	return true
}

// reconcileQuotaWaitAfterStoppedFinalization preserves durable quota waits after an unrequested
// process exit, re-registers the stopped session at the release gate, and counts crashes that
// occur after a quota-gate reopen toward quotaGateMaxRefusals. If a requested stop arrived after
// settleQuotaWaitsOnStop, any remaining wait rows are canceled here.
func (m *Manager) reconcileQuotaWaitAfterStoppedFinalization(ctx context.Context, session *Session) {
	if m == nil || session == nil {
		return
	}
	if ctx == nil {
		ctx = m.fallbackLifecycleContext()
	}
	if !isUnrequestedProcessExit(session) {
		m.cancelQuotaWaitsOnRequestedExit(ctx, session)
		return
	}
	if m.daemonShuttingDown() || m.quotaGateClosed() || m.inputQueue == nil {
		return
	}
	waits, err := m.inputQueue.PendingQuotaWaits(ctx, session.ID)
	if err != nil {
		m.sessionLogger(session).WarnContext(
			ctx, "session: read pending quota waits after process exit failed; scheduling retry", "error", err,
		)
		m.scheduleQuotaExitScanRetry(session.ID)
		return
	}
	if len(waits) == 0 {
		m.quotaReopen.clear(session.ID)
		m.clearQuotaReopenFailures(session.ID)
		return
	}
	if waits[0].Status == store.SessionInputQueueStatusDispatching {
		return
	}
	if !claimQuotaWaitExitReconcile(session) {
		return
	}
	provider, err := m.recoverShutdownQuotaWaitSession(ctx, session.ID)
	if err != nil {
		m.sessionLogger(session).WarnContext(
			ctx, "session: register quota wait after process exit failed; scheduling retry", "error", err,
		)
		m.scheduleQuotaExitScanRetry(session.ID)
		return
	}
	if m.quotaReopen.take(session.ID) {
		if provider != "" {
			m.handleQuotaReopenFailure(ctx, session.ID, "crash_after_reopen", quotaReopenCrashError(session))
		}
		m.refreshQuotaWaitSessionByID(ctx, session.ID)
		return
	}
	m.refreshQuotaWaitSessionByID(ctx, session.ID)
	if provider != "" {
		m.recheckQuotaGatePoolAfterRefusal(session.ID, nil)
	}
}

func (m *Manager) cancelQuotaWaitsOnRequestedExit(ctx context.Context, session *Session) {
	m.quotaReopen.clear(session.ID)
	if m.preservesQuotaWaitsForFinalization(session) {
		return
	}
	if err := m.cancelQuotaWaitsForLifecycle(ctx, session.ID, "session_stopped"); err != nil {
		m.sessionLogger(session).WarnContext(
			ctx, "session: cancel quota waits after requested stop during exit failed", "error", err,
		)
	}
}

func (m *Manager) scheduleQuotaExitScanRetry(sessionID string) {
	if m == nil || strings.TrimSpace(sessionID) == "" {
		return
	}
	m.scheduleQuotaBootScan(
		quotaBootScanDue{sessions: map[string]struct{}{sessionID: {}}},
		m.quotaBootScan.initialDelay(),
	)
}

func quotaReopenCrashError(session *Session) error {
	if info := session.Info(); info != nil {
		if detail := strings.TrimSpace(info.StopDetail); detail != "" {
			return fmt.Errorf("agent exited after quota reopen: %s", detail)
		}
	}
	return errors.New("agent exited after quota reopen")
}
