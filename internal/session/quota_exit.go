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

// stopCauseEndsQuotaWait reports stop causes that intentionally end a session and therefore
// terminate pending quota waits: operator/agent/parent stops, archive, delete, conversation
// clear/rewind, session move, worker TTL, owner release, hook denial, timeout, and inactivity.
// CauseProcessExited, CauseQuotaWait and CauseNone keep the waits, and the session resumes when quota
// returns. The callers decide CauseFailed: only a fatal prompt failure keeps the waits.
func stopCauseEndsQuotaWait(cause StopCause) bool {
	switch cause {
	case CauseUserRequested,
		CauseClearConversation,
		CauseConversationRewind,
		CauseMove,
		CauseSpawnTTLExpired,
		CauseOwnerReleased,
		CauseHookDenied,
		CauseTimeout,
		CauseInactivity:
		return true
	default:
		return false
	}
}

func isUnrequestedProcessExit(session *Session) bool {
	if session == nil {
		return false
	}
	session.mu.RLock()
	cause := session.stopCause
	initiated := session.stopInitiated
	shutdownExit := session.daemonShutdownExit
	fatalPrompt := session.fatalPromptFailure
	session.mu.RUnlock()
	if shutdownExit || initiated || cause == CauseShutdown {
		return false
	}
	if cause == CauseFailed && !fatalPrompt {
		return false
	}
	return !stopCauseEndsQuotaWait(cause)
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
	crashErr := quotaReopenCrashError(session)
	if err := m.reconcileStoppedQuotaWaitExit(
		ctx, session.ID, crashErr, func() bool { return claimQuotaWaitExitReconcile(session) },
	); err != nil {
		m.sessionLogger(session).WarnContext(
			ctx, "session: reconcile quota wait after process exit failed; scheduling retry", "error", err,
		)
		m.scheduleQuotaExitScanRetry(session.ID, crashErr)
	}
}

// reconcileStoppedQuotaWaitExit owns the stopped-session exit decision for both the immediate
// post-finalization pass and any scheduled retry: register the stopped session (keeping continue
// rows regardless of restart.auto_continue, which applies at boot only), then count the exit if it
// followed a quota reopen before any permit can go out, or recheck the pool otherwise.
func (m *Manager) reconcileStoppedQuotaWaitExit(
	ctx context.Context,
	sessionID string,
	crashErr error,
	claim func() bool,
) error {
	if m == nil || m.daemonShuttingDown() || m.quotaGateClosed() || m.inputQueue == nil {
		return nil
	}
	if _, live := m.Get(sessionID); live {
		return nil
	}
	waits, err := m.inputQueue.PendingQuotaWaits(ctx, sessionID)
	if err != nil {
		return fmt.Errorf("session: read pending quota waits of %q after exit: %w", sessionID, err)
	}
	if len(waits) == 0 {
		m.quotaReopen.clear(sessionID)
		m.clearQuotaReopenFailures(sessionID)
		return nil
	}
	if waits[0].Status == store.SessionInputQueueStatusDispatching {
		return nil
	}
	if claim != nil && !claim() {
		return nil
	}
	if _, err := m.readMetaWithContext(ctx, sessionID); errors.Is(err, ErrSessionNotFound) {
		m.quotaReopen.clear(sessionID)
		return nil
	} else if err != nil {
		return fmt.Errorf("session: read quota wait metadata of %q after exit: %w", sessionID, err)
	}
	wait, key, notBefore, entryIDs := quotaWaitGateRegistration(waits)
	if wait == nil {
		m.quotaReopen.clear(sessionID)
		return nil
	}
	if wait.UnconfirmedWrite || wait.Attempt >= quotaGateMaxRefusals {
		m.quotaReopen.clear(sessionID)
		m.unregisterQuotaGateSession(sessionID)
		return nil
	}
	if m.quotaReopen.take(sessionID) {
		if crashErr == nil {
			crashErr = errors.New("agent exited after quota reopen")
		}
		m.registerAndCountQuotaReopenCrash(ctx, sessionID, key, wait.WaitStartedAt, notBefore, entryIDs, crashErr)
		m.refreshQuotaWaitSessionByID(ctx, sessionID)
		return nil
	}
	if m.registerLimitWait(ctx, sessionID, wait, waits[0].ID, true) {
		return nil
	}
	m.registerQuotaGateWait(sessionID, key, wait.WaitStartedAt, notBefore, false, true, entryIDs...)
	m.refreshQuotaWaitSessionByID(ctx, sessionID)
	if key.provider != "" {
		m.recheckQuotaGatePoolAfterRefusal(sessionID, nil)
	}
	return nil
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

func (m *Manager) scheduleQuotaExitScanRetry(sessionID string, crashErr error) {
	if m == nil || strings.TrimSpace(sessionID) == "" {
		return
	}
	if crashErr == nil {
		crashErr = errors.New("agent exited after quota reopen")
	}
	m.scheduleQuotaBootScan(
		quotaBootScanDue{
			sessions: map[string]struct{}{sessionID: {}},
			exitErrs: map[string]error{sessionID: crashErr},
		},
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
