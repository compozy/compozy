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

// CheckActBudget applies the same spend fence before a schedule creates its child.
func (m *Manager) CheckActBudget(ctx context.Context, id string) error {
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
	if info.State == StateStopped {
		if info.StopReason != store.StopShutdown {
			return ErrSessionNotActive
		}
		_, err = m.Resume(ctx, sessionID)
		return err
	}
	m.startNextQueuedInputPromptWithContext(ctx, sessionID)
	return nil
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
