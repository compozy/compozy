package session

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
)

var (
	errQuotaWaitReopenAborted  = errors.New("session: quota wait removed before reopen")
	errQuotaWaitReopenDeferred = errors.New("session: quota wait pool closed or permit revoked before reopen")
)

type quotaWaitReopenPermitContextKey struct{}

func withQuotaWaitReopenPermit(ctx context.Context, permit *quotaGatePermit) context.Context {
	if permit == nil {
		return ctx
	}
	return context.WithValue(ctx, quotaWaitReopenPermitContextKey{}, permit)
}

func quotaWaitReopenPermitFromContext(ctx context.Context) *quotaGatePermit {
	if ctx == nil {
		return nil
	}
	permit, ok := ctx.Value(quotaWaitReopenPermitContextKey{}).(*quotaGatePermit)
	if !ok {
		return nil
	}
	return permit
}

func (m *Manager) quotaGatePermitMatches(sessionID string, expected *quotaGatePermit) bool {
	if expected == nil {
		return true
	}
	g := &m.quotaGate
	g.mu.Lock()
	defer g.mu.Unlock()
	return !g.closed && g.permits[sessionID] == expected
}

// reopenStoppedQuotaWaitSessionWithPermit reopens a stopped session when the release gate grants a permit.
// Quota wait reopens do not consume the restart attempt limit.
func (m *Manager) reopenStoppedQuotaWaitSessionWithPermit(
	ctx context.Context,
	sessionID string,
	permit *quotaGatePermit,
) bool {
	if m == nil || strings.TrimSpace(sessionID) == "" {
		return false
	}
	if permit != nil && !m.quotaGatePermitMatches(sessionID, permit) {
		m.recheckQuotaGatePoolAfterRefusal(sessionID, nil)
		return false
	}
	if liveSess, live := m.Get(sessionID); live {
		return liveSess.Info().State == StateActive
	}
	meta, err := m.readMetaWithContext(ctx, sessionID)
	if err != nil {
		m.handleQuotaReopenFailure(ctx, sessionID, "read_meta", err)
		return false
	}
	if State(meta.State) != StateStopped {
		m.unregisterQuotaGateSession(sessionID)
		return false
	}
	if err := m.requireSessionUnarchived(ctx, meta.WorkspaceID, sessionID); err != nil {
		if errors.Is(err, ErrSessionArchived) {
			m.unregisterQuotaGateSession(sessionID)
			return false
		}
		m.handleQuotaReopenFailure(ctx, sessionID, "check_archived", err)
		return false
	}
	hasWait, waitErr := m.hasPendingQuotaWait(ctx, sessionID)
	if waitErr != nil {
		m.handleQuotaReopenFailure(ctx, sessionID, "pending_wait", waitErr)
		return false
	}
	if !hasWait {
		m.unregisterQuotaGateSession(sessionID)
		return false
	}
	m.quotaReopen.mark(sessionID)
	reopenCtx := withQuotaWaitReopenPermit(ctx, permit)
	resumed, err := m.resumeUnlessHeld(reopenCtx, sessionID, resumeQuotaWaitReopen)
	if err != nil {
		m.quotaReopen.clear(sessionID)
		m.handleQuotaWaitResumeError(ctx, sessionID, err)
		return false
	}
	if resumed != nil {
		m.refreshQuotaWaitSession(ctx, resumed)
		if proc := resumed.processHandle(); proc != nil && isProcessDone(proc) {
			return false
		}
	}
	return true
}

func (m *Manager) handleQuotaWaitResumeError(ctx context.Context, sessionID string, err error) {
	switch {
	case errors.Is(err, errQuotaWaitReopenAborted),
		errors.Is(err, ErrSessionArchived),
		errors.Is(err, ErrSessionNotFound):
		m.unregisterQuotaGateSession(sessionID)
	case errors.Is(err, errQuotaWaitReopenDeferred):
		// Pool closed or permit revoked/expired; keep wait row and registration, then re-evaluate once outside g.mu.
		m.recheckQuotaGatePoolAfterRefusal(sessionID, nil)
	default:
		m.handleQuotaReopenFailure(ctx, sessionID, sessionStartActionResume, err)
	}
}

// verifyQuotaWaitReopenAdmitted rechecks the durable wait row, permit identity, and pool state
// after resume owns the session so a concurrent operator stop, archive, delete, or pool closure
// cannot start a provider process.
func (m *Manager) verifyQuotaWaitReopenAdmitted(ctx context.Context, target string) error {
	if m == nil || m.inputQueue == nil {
		return errQuotaWaitReopenAborted
	}
	waits, err := m.inputQueue.PendingQuotaWaits(ctx, target)
	if err != nil {
		return fmt.Errorf("session: verify quota wait before reopen %q: %w", target, err)
	}
	if len(waits) == 0 || waits[0].QuotaWait == nil {
		m.unregisterQuotaGateSession(target)
		return errQuotaWaitReopenAborted
	}
	wait := waits[0].QuotaWait
	if limitSelectionPending(wait) {
		return errQuotaWaitReopenDeferred
	}
	key := makeQuotaGateKey(wait.RouteID, wait.Provider, wait.Model)
	var notBefore time.Time
	if wait.NotBefore != nil {
		notBefore = wait.NotBefore.UTC()
	}
	entryIDs := make([]string, 0, len(waits))
	for i := range waits {
		if waits[i].ID != "" {
			entryIDs = append(entryIDs, waits[i].ID)
		}
	}
	expectedPermit := quotaWaitReopenPermitFromContext(ctx)

	g := &m.quotaGate
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return errQuotaWaitReopenDeferred
	}
	if expectedPermit != nil {
		current := g.permits[target]
		if current != expectedPermit {
			return errQuotaWaitReopenDeferred
		}
		if current.operatorForced {
			return nil
		}
	}
	state, routed := m.lookupProviderPool(wait.Provider, wait.Model)
	if routed && (state.Status != ProviderPoolOpen || !state.ResumeSessions) {
		if current := g.permits[target]; current != nil && !current.operatorForced {
			m.revokeAndStopPoolReleaseLocked(target, current.key)
		}
		m.registerQuotaGateWaitLocked(target, key, wait.WaitStartedAt, notBefore, false, false, entryIDs...)
		return errQuotaWaitReopenDeferred
	}
	return nil
}

// admitQueuedInputQuotaGate atomically validates and consumes the live quota gate permit
// immediately before prompt submission. If the permit was revoked or the pool closed after
// the claim check, the claimed entry (and any batched followers) are released back to queued.
func (m *Manager) admitQueuedInputQuotaGate(
	session *Session,
	target string,
	entry *queuedInput,
) bool {
	if m == nil || entry == nil {
		return true
	}
	if m.consumeQuotaGateForQueuedInput(session, target, entry) {
		if entry.quotaWait != nil {
			m.shiftWorkerTTLForQuotaWait(
				m.fallbackLifecycleContext(),
				session,
				entry.quotaWait.WaitStartedAt,
				entry.quotaWait.RefusedAt,
				m.now().UTC(),
			)
		}
		return true
	}
	m.releaseQueuedInput(session, target, entry.id, entry.attemptCount)
	m.releaseQueuedInputBatch(session, target, entry.batch)
	m.quotaReopen.clear(target)
	m.recheckQuotaGatePoolAfterRefusal(target, entry)
	return false
}

func (m *Manager) recheckQuotaGatePoolAfterRefusal(sessionID string, entry *queuedInput) {
	g := &m.quotaGate
	g.mu.Lock()
	closed := g.closed
	permit := g.permits[sessionID]
	hasUnusedPermit := permit != nil && !permit.dispatched
	key, registered := g.sessions[sessionID]
	g.mu.Unlock()
	if closed {
		return
	}
	if hasUnusedPermit {
		m.dispatchQuotaWaitSession(sessionID)
		return
	}
	provider := ""
	if registered {
		provider = key.provider
	}
	if provider == "" && entry != nil && entry.quotaWait != nil {
		provider = strings.TrimSpace(entry.quotaWait.Provider)
	}
	if provider == "" {
		return
	}
	m.evaluateQuotaPools(provider, false)
}

func (m *Manager) consumeQuotaGateForQueuedInput(
	target *Session,
	sessionID string,
	entry *queuedInput,
) bool {
	now := m.now().UTC()
	if entry.quotaWait != nil {
		return m.consumeQuotaWaitPermit(target, sessionID, entry, now)
	}
	return m.consumeNonWaitQuotaPermit(target, sessionID, entry)
}

func (m *Manager) consumeQuotaWaitPermit(
	target *Session,
	sessionID string,
	entry *queuedInput,
	now time.Time,
) bool {
	wait := entry.quotaWait
	if target != nil && wait.SourceTurnID != "" && target.CurrentTurnID() == wait.SourceTurnID {
		return false
	}
	key := makeQuotaGateKey(wait.RouteID, wait.Provider, wait.Model)
	var notBefore time.Time
	if wait.NotBefore != nil {
		notBefore = wait.NotBefore.UTC()
	}

	g := &m.quotaGate
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return false
	}
	decision, handled := m.evaluatePermittedQuotaWaitLocked(
		sessionID, key, entry.id, wait, notBefore, now,
	)
	if !handled || decision != quotaGateRun {
		return false
	}
	m.consumePermitLocked(sessionID, entry.id)
	return true
}

func (m *Manager) consumeNonWaitQuotaPermit(
	target *Session,
	sessionID string,
	entry *queuedInput,
) bool {
	queueEntry := store.SessionInputQueueEntry{
		ID:              entry.id,
		SessionID:       sessionID,
		OwnerKind:       entry.ownerKind,
		SyntheticPrompt: entry.syntheticPrompt,
		EnqueuedAt:      entry.enqueuedAt,
	}
	if !waitsForProviderReset(&queueEntry) || target == nil || target.isInternalRole() ||
		queuedSyntheticKind(entry.syntheticPrompt) == acp.PromptSyntheticKindAutomationAct {
		return true
	}
	g := &m.quotaGate
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return false
	}
	state, key, routed := m.nextTurnProviderPoolForSession(target)
	if decision, handled := m.evaluateNonWaitPermitLocked(target.ID, entry.id, state, routed); handled {
		if decision != quotaGateRun {
			return false
		}
		m.consumePermitLocked(target.ID, entry.id)
		return true
	}
	return m.evaluateUnpermittedNonWaitLocked(
		target.ID, &queueEntry, state, key, routed, m.now().UTC(),
	) == quotaGateRun
}

func (m *Manager) consumePermitLocked(sessionID, entryID string) {
	m.quotaGate.cancelSelectionLocked(sessionID)
	g := &m.quotaGate
	if permit := g.permits[sessionID]; permit != nil {
		permit.dispatched = true
		permit.activeTurn = true
		permit.firstOutput = false
		permit.activeEntryID = strings.TrimSpace(entryID)
		permit.expirySeq++
		if permit.expiryTimer != nil {
			permit.expiryTimer.Stop()
			permit.expiryTimer = nil
		}
	}
	if key, ok := g.sessions[sessionID]; ok {
		delete(g.sessions, sessionID)
		if pool := g.pools[key]; pool != nil {
			delete(pool.entries, sessionID)
			if len(pool.entries) == 0 && !pool.releasing {
				m.cancelPoolTimerLocked(pool)
				delete(g.pools, key)
			}
		}
	}
}
