package session

import (
	"context"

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
