package session

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcript"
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

// Only blocked alarms need another selection. Provider resets and Act maintenance
// start their own selection when the corresponding input can run.
func (m *Manager) selectUnblockedInput(
	ctx context.Context, session *Session, selected *store.SessionInputQueueEntry,
) (deferred []string, ready, retry bool) {
	_, limited := m.sessionProviderLimit(session)
	for {
		// The cancellation retry restarts selection after the refused queue head is gone.
		if _, refused := m.refusedRestartInputs.Load(selected.ID); refused {
			return deferred, false, false
		}
		_, waiting := m.deferredActInputs.Load(selected.ID)
		dropped, dropFailed := m.dropEndedQuotaReplay(ctx, session, selected)
		if dropFailed {
			// The followers of that message are also in the queue, so no later entry starts before the retry.
			return deferred, false, true
		}
		if !waiting && !dropped {
			gateDecision := m.evaluateQuotaGateForEntry(session, selected)
			blocked := gateDecision != quotaGateRun ||
				(limited && waitsForProviderReset(selected)) ||
				selected.OwnerKind == store.SessionInputOwnerSynthetic &&
					m.earlyStopWakeBlocked(ctx, session.ID, selected.SyntheticPrompt)
			if !blocked {
				return deferred, true, false
			}
			if selected.QuotaWait != nil && selected.QuotaWait.Mode == store.SessionInputQuotaWaitModeReplay &&
				gateDecision != quotaGateRun {
				return deferred, false, false
			}
			if gateDecision == quotaGateRun {
				retry = true
			}
		}
		deferred = append(deferred, selected.ID)
		next, found, err := m.inputQueue.PeekNext(ctx, session.ID, deferred...)
		if err != nil {
			m.sessionLogger(session).Warn("session: peek past deferred wake failed", "error", err)
			return deferred, false, true
		}
		if !found {
			return deferred, false, retry && (!limited || !m.awaitProviderReset(session))
		}
		*selected = next
	}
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

// waitsForProvider reports whether an input can wait for a later provider start. Only the operator's own input
// without a pinned runtime can: it follows the runtime of the session, so it blocks no input that could run.
func waitsForProvider(entry *queuedInput, cause error) bool {
	if _, unready := errors.AsType[*promptRuntimeError](cause); !unready || errors.Is(cause, context.Canceled) {
		return false
	}
	return entry.syntheticPrompt == nil && len(entry.origin) == 0 && runtimeSelectionFromStore(entry.runtime) == nil
}

// holdQueuedInputForProvider returns the input to the queue and shows why it did not start. Nothing selects the
// queue again here, so a provider that cannot start is not started in a loop.
func (m *Manager) holdQueuedInputForProvider(session *Session, target string, entry *queuedInput, cause error) {
	ctx := m.fallbackLifecycleContext()
	m.releaseQueuedInput(session, target, entry.id, entry.attemptCount)
	m.sessionLogger(session).Warn(
		"session: queued input waits for a provider", "entry_id", entry.id, "error", cause,
	)
	turnID, err := m.newPromptTurnID()
	if err != nil {
		m.sessionLogger(session).Warn("session: mark queued input waiting failed", "entry_id", entry.id, "error", err)
		return
	}
	m.emitTranscriptMarker(
		ctx, session, turnID, transcript.MarkerProviderFailure,
		"The queued message still waits. "+cause.Error(),
		queueEntryEvidence(entry.id, entry.sessionGeneration, store.SessionInputQueueStatusQueued, entry.mode, 0),
	)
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

// A malformed origin can stop request preparation before it assigns a turn.
// The recorder still requires a turn ID for the rejection marker.
func (m *Manager) emitQueuedInputFailure(
	ctx context.Context,
	session *Session, entry *queuedInput, requestTurnID, summary string, cause error,
) {
	turnID := firstTrimmedNonEmpty(requestTurnID, entry.turnID)
	if turnID == "" {
		var err error
		turnID, err = m.newPromptTurnID()
		if err != nil {
			m.sessionLogger(session).
				Warn("Cannot identify the rejected queue entry.", "entry_id", entry.id, "error", err)
			return
		}
	}
	m.emitTranscriptMarker(
		ctx, session, turnID, transcript.MarkerPromptDropped, summary,
		failedQueueEvidence(entry, cause),
	)
}

func inputDispatchFailureCode(cause error) string {
	switch {
	case errors.Is(cause, context.DeadlineExceeded):
		return runtimeActivityKindTimeout
	case errors.Is(cause, context.Canceled):
		return "canceled"
	case errors.Is(cause, ErrValidation):
		return "invalid_input"
	}
	if _, ok := errors.AsType[*promptRuntimeError](cause); ok {
		return "provider_unavailable"
	}
	if _, ok := errors.AsType[*ProviderStartError](cause); ok {
		return "provider_unavailable"
	}
	return "dispatch_failed"
}

func (m *Manager) claimSelectedQueuedInput(
	ctx context.Context,
	session *Session,
	target string,
	selected *store.SessionInputQueueEntry,
	deferred []string,
) (store.SessionInputQueueEntry, bool, error) {
	var entry store.SessionInputQueueEntry
	var claimed bool
	claim := func(ctx context.Context) error {
		var err error
		entry, claimed, err = m.inputQueue.ClaimSelected(ctx, target, selected.ID, deferred...)
		return err
	}
	var err error
	if selected.HumanIngress && !selected.AppIngress {
		err = claim(ctx)
	} else {
		err = m.withDailyBudgetAdmission(ctx, target, claim)
	}
	if err != nil {
		return store.SessionInputQueueEntry{}, false, err
	}
	m.applyQueuedInputInstancePause(ctx, session, entry.PausedInstance)
	return entry, claimed, nil
}

func (m *Manager) handleChangedQueuedInputClaim(
	session *Session,
	target string,
	selectedID string,
	entry *store.SessionInputQueueEntry,
	attempt int,
) bool {
	if !m.releaseQueuedInput(session, target, entry.ID, entry.AttemptCount) {
		return false
	}
	if attempt == maxQueuedInputSelectAttempts {
		m.sessionLogger(session).Warn(
			"session: queued input selection kept changing; retrying shortly",
			"peeked_entry_id", selectedID, "claimed_entry_id", entry.ID, "attempts", attempt,
		)
	}
	return true
}

// retryQueuedInputDispatch returns the entry to the queue when the cause is not a failure of the entry.
func (m *Manager) retryQueuedInputDispatch(session *Session, target string, entry *queuedInput, cause error) bool {
	retryLookup := errors.Is(cause, errSpawnWakeLookup) || errors.Is(cause, store.ErrDailyBudgetRecoveryPending)
	waitForChild := errors.Is(cause, errSpawnWakeInputPending)
	notActive := errors.Is(cause, ErrSessionNotActive)
	if !errors.Is(cause, ErrPromptInProgress) && !notActive && !retryLookup && !waitForChild {
		return false
	}
	m.releaseQueuedInput(session, target, entry.id, entry.attemptCount)
	if notActive && entry.quotaWait != nil && isUnrequestedProcessExit(session) {
		if _, live := m.Get(target); !live {
			m.reconcileQuotaWaitAfterStoppedFinalization(m.fallbackLifecycleContext(), session)
		}
	}
	if retryLookup {
		m.sessionLogger(session).Warn("session: retry child wake lookup", "entry_id", entry.id, "error", cause)
	}
	if retryLookup || waitForChild {
		m.scheduleQueuedInputReselect(target)
	}
	return true
}
