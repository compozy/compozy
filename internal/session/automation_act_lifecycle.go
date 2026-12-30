package session

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/store"
)

type ActTurnNotifier func(context.Context, PromptRunIdentity, string)

func (m *Manager) SetActTurnSettled(notify ActTurnNotifier) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.actTurnSettled = notify
}

func (m *Manager) notifyActTurnSettled(ctx context.Context, identity PromptRunIdentity, refusal string) {
	m.mu.RLock()
	notify := m.actTurnSettled
	m.mu.RUnlock()
	if notify != nil {
		notify(ctx, identity, refusal)
	}
}

// CheckInstanceBudget checks the main session spend limit before a child starts.
func (m *Manager) CheckInstanceBudget(ctx context.Context, id string) error {
	guard, ok := m.promptAdmissionStore.(interface {
		AdmitDailyBudgetTurn(context.Context, string) (bool, *store.InstancePauseTrip, error)
	})
	if !ok {
		return store.ErrDailyBudgetRecoveryPending
	}
	var trip *store.InstancePauseTrip
	err := m.withDailyBudgetAdmission(ctx, id, func(locked context.Context) error {
		allowed, paused, err := guard.AdmitDailyBudgetTurn(locked, id)
		if err != nil {
			return err
		}
		trip = paused
		if !allowed {
			return &store.DailyBudgetTurnBlockedError{PausedInstance: paused}
		}
		return nil
	})
	if trip != nil && m.instancePaused != nil {
		if effectErr := m.instancePaused(ctx, *trip); effectErr != nil {
			return effectErr
		}
	}
	return err
}

// ErrActDeferred preserves a receipt while the admission check cannot permit work.
var ErrActDeferred = errors.New("session: Act admission deferred")

func (m *Manager) deferActInput(s *Session, target string, entry *queuedInput, cause error) bool {
	if queuedSyntheticKind(entry.syntheticPrompt) != acp.PromptSyntheticKindAutomationAct ||
		(!errors.Is(cause, ErrActDeferred) && !errors.Is(cause, store.ErrDailyBudgetTurnBlocked) &&
			!errors.Is(cause, store.ErrDailyBudgetRecoveryPending)) {
		return false
	}
	m.deferredActInputs.Store(entry.id, target)
	if m.releaseQueuedInput(s, target, entry.id, entry.attemptCount) {
		m.startNextQueuedInputPrompt(target)
	}
	return true
}

func (m *Manager) RetryDeferredActs() {
	targets := make(map[string]bool)
	m.deferredActInputs.Range(func(key, value any) bool {
		if id, ok := value.(string); ok && m.deferredActInputs.CompareAndDelete(key, value) {
			targets[id] = true
		}
		return true
	})
	for id := range targets {
		m.startNextQueuedInputPrompt(id)
	}
}

// A continuation changes the receipt turn atomically. An interrupted original
// therefore still needs recovery unless its restart boundary has expired.
func (m *Manager) interruptedActState(ctx context.Context, id, turn string) (string, error) {
	if _, held := m.restartInputsHeld.Load(id); held {
		return "", ErrActDeferred
	}
	if active, ok := m.Get(id); ok && active.IsPrompting() && active.CurrentTurnID() == turn {
		return "", ErrActDeferred
	}
	meta, err := m.readMetaWithContext(ctx, id)
	if err != nil {
		return "", err
	}
	checkpoint, pending, err := m.pendingRestartCheckpoint(ctx, &meta)
	if err != nil {
		return "", err
	}
	if _, held := m.restartInputsHeld.Load(id); held {
		return "", ErrActDeferred
	}
	if !pending || checkpoint.TurnID != turn {
		return "skipped", nil
	}
	return "interrupted", nil
}

func (m *Manager) ResumeInterruptedAct(ctx context.Context, id, turn string) error {
	if filter := m.actRestartFilter.Load(); filter != nil {
		ctx = filter.WithContext(ctx)
	}
	if RestartResumeBlocked(ctx, id) {
		return ErrActDeferred
	}
	resumed, err := m.resumeInterruptedSession(ctx, id, turn)
	if err != nil {
		return err
	}
	if !resumed {
		// Reconcile again if the restart boundary changed during admission.
		return ErrActDeferred
	}
	return nil
}

func (m *Manager) ResumeQueuedAct(ctx context.Context, sessionID, runID string) error {
	repo, ok := m.inputQueueStore.(automationActStore)
	if !ok {
		return ErrActDeferred
	}
	entry, err := repo.AutomationActInput(ctx, runID)
	if err != nil || entry.SessionID != sessionID || entry.Status != store.SessionInputQueueStatusQueued {
		return err
	}
	info, err := m.Status(ctx, sessionID)
	if err != nil {
		return err
	}
	if info.ReplacedBySessionID != "" {
		return &store.SessionReplacedError{SuccessorID: info.ReplacedBySessionID}
	}
	switch info.State {
	case StateStopped:
		if info.StopReason != store.StopShutdown {
			return ErrSessionNotActive
		}
		if filter := m.actRestartFilter.Load(); filter != nil {
			ctx = filter.WithContext(ctx)
		}
		if RestartResumeBlocked(ctx, sessionID) || m.restartAncestorBlocked(ctx, info.Lineage) {
			return ErrActDeferred
		}
		_, err = m.Resume(ctx, sessionID)
		return err
	case StateActive:
		if _, held := m.restartInputsHeld.Load(sessionID); held {
			return ErrActDeferred
		}
		m.startNextQueuedInputPromptWithContext(ctx, sessionID)
		return nil
	default:
		// Selection cannot dispatch while a session starts or stops.
		return ErrActDeferred
	}
}

func (m *Manager) CheckingActDelivery(sessionID string) bool {
	if m.deliveryChecks == nil {
		return false
	}
	busy := false
	m.deliveryChecks.running.Range(func(key, _ any) bool {
		if id, ok := key.([2]string); ok && id[0] == sessionID {
			busy = true
		}
		return !busy
	})
	return busy
}
