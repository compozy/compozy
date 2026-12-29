package daemon

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/settings"
)

func (a daemonSettingsRuntimeApplier) applyGlobalMonthlyBudget(
	ctx context.Context,
	previous, next *config.Config,
) *settings.ApplyFailure {
	prior, desired := previous.Agents.AlwaysOn, next.Agents.AlwaysOn
	if prior.MonthlyTokenLimit == desired.MonthlyTokenLimit && prior.MonthlyUSDLimit == desired.MonthlyUSDLimit {
		return nil
	}
	db, ok := a.state.registry.(interface {
		SetGlobalMonthlyBudget(context.Context, agentinstance.MonthlyBudgetLimits) error
	})
	observer, ready := a.state.observer.(interface {
		WithDailyBudgetMutation(context.Context, func(context.Context) error) error
		ReconcileDailyBudgetReceipts(context.Context) error
	})
	const summary = "Cannot apply the monthly budget."
	if !ok || !ready {
		failure := configApplyFailureMessage("agents.always_on", summary, "The monthly budget service is unavailable.")
		return &failure
	}
	err := observer.WithDailyBudgetMutation(ctx, func(ctx context.Context) error {
		limits := agentinstance.MonthlyBudgetLimits{Tokens: desired.MonthlyTokenLimit, USD: desired.MonthlyUSDLimit}
		if err := db.SetGlobalMonthlyBudget(ctx, limits); err != nil {
			return err
		}
		if limits.Enabled() {
			if err := observer.ReconcileDailyBudgetReceipts(ctx); err != nil {
				// Restore the prior cap before releasing the admission fence.
				rollback := db.SetGlobalMonthlyBudget(
					context.WithoutCancel(ctx),
					agentinstance.MonthlyBudgetLimits{Tokens: prior.MonthlyTokenLimit, USD: prior.MonthlyUSDLimit},
				)
				return errors.Join(err, rollback)
			}
		}
		return nil
	})
	if err == nil {
		return nil
	}
	failure := configApplyFailure("agents.always_on", summary, err)
	return &failure
}
