package daemon

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/settings"
	"github.com/compozy/compozy/internal/store/globaldb"
)

var errMonthlyBudgetUnavailable = errors.New("monthly budget service unavailable")

func (a daemonSettingsRuntimeApplier) applyGlobalMonthlyBudget(
	ctx context.Context,
	previous, next *config.Config,
) *settings.ApplyFailure {
	prior, desired := previous.Agents.AlwaysOn, next.Agents.AlwaysOn
	if prior.MonthlyTokenLimit == desired.MonthlyTokenLimit && prior.MonthlyUSDLimit == desired.MonthlyUSDLimit {
		return nil
	}
	limits := agentinstance.MonthlyBudgetLimits{Tokens: desired.MonthlyTokenLimit, USD: desired.MonthlyUSDLimit}
	if err := a.state.publishMonthlyBudget(ctx, limits, nil); err != nil {
		const summary = "Cannot apply the monthly budget."
		if errors.Is(err, errMonthlyBudgetUnavailable) {
			failure := configApplyFailureMessage(
				"agents.always_on",
				summary,
				"The monthly budget service is unavailable.",
			)
			return &failure
		}
		failure := configApplyFailure("agents.always_on", summary, err)
		return &failure
	}
	return nil
}

func (d *Daemon) configureBootMonthlyBudget(ctx context.Context, state *bootState) error {
	db, ok := state.registry.(interface {
		Instances() *globaldb.InstanceRepo
		SetGlobalMonthlyBudget(context.Context, agentinstance.MonthlyBudgetLimits) error
	})
	if !ok {
		return nil
	}
	cfg := state.currentConfig().Agents.AlwaysOn
	limits := agentinstance.MonthlyBudgetLimits{Tokens: cfg.MonthlyTokenLimit, USD: cfg.MonthlyUSDLimit}
	month := agentinstance.BudgetMonth(d.currentTime())
	// Boot recovery already scanned every owner if the shared limit was active.
	// On first activation, reconcile the other ledgers before the store assesses usage.
	active, err := db.Instances().SharedMonthlyLimitEnabled(ctx)
	if err != nil {
		return err
	}
	if limits.Enabled() && !active {
		err = state.publishMonthlyBudget(ctx, limits, nil)
	} else {
		err = db.SetGlobalMonthlyBudget(ctx, limits)
	}
	if errors.Is(err, agentinstance.ErrBudgetHistoryUncertain) {
		state.pendingMonthlyBudget.Store(&deferredMonthlyLimit{month: month, limits: limits})
		state.logger.WarnContext(
			ctx,
			"Usage history is incomplete. The daemon kept the previous shared monthly limits.",
		)
		return nil
	}
	return err
}

type deferredMonthlyLimit struct {
	month  string
	limits agentinstance.MonthlyBudgetLimits
}

func (state *bootState) retryMonthlyBudget(ctx context.Context, now time.Time) error {
	pending := state.pendingMonthlyBudget.Load()
	if pending == nil || pending.month == agentinstance.BudgetMonth(now) {
		return nil
	}
	err := state.publishMonthlyBudget(ctx, pending.limits, pending)
	if errors.Is(err, agentinstance.ErrBudgetHistoryUncertain) {
		state.pendingMonthlyBudget.CompareAndSwap(
			pending,
			&deferredMonthlyLimit{month: agentinstance.BudgetMonth(now), limits: pending.limits},
		)
		return nil
	}
	return err
}

func (state *bootState) publishMonthlyBudget(
	ctx context.Context,
	limits agentinstance.MonthlyBudgetLimits,
	retry *deferredMonthlyLimit,
) error {
	db, ok := state.registry.(interface {
		Instances() *globaldb.InstanceRepo
		SetGlobalMonthlyBudget(context.Context, agentinstance.MonthlyBudgetLimits) error
	})
	observer, ready := state.observer.(interface {
		WithDailyBudgetMutation(context.Context, func(context.Context) error) error
		ReconcileDailyBudgetInstance(context.Context, string) error
	})
	if !ok || !ready {
		return errMonthlyBudgetUnavailable
	}
	return observer.WithDailyBudgetMutation(ctx, func(ctx context.Context) error {
		// A settings change can supersede the retry while it waits for admission.
		if retry != nil && state.pendingMonthlyBudget.Load() != retry {
			return nil
		}
		if limits.Enabled() {
			query := agentinstance.ListQuery{AllProfiles: true, AllWorkspaces: true, IncludeArchived: true, Limit: 100}
			if err := visitBudgetInstances(ctx, db.Instances(), query, func(instance agentinstance.Instance) error {
				return observer.ReconcileDailyBudgetInstance(ctx, instance.ID)
			}); err != nil {
				return err
			}
		}
		if err := db.SetGlobalMonthlyBudget(ctx, limits); err != nil {
			return err
		}
		state.pendingMonthlyBudget.Store(nil)
		return nil
	})
}

func visitBudgetInstances(
	ctx context.Context,
	repo *globaldb.InstanceRepo,
	query agentinstance.ListQuery,
	visit func(agentinstance.Instance) error,
) error {
	for {
		page, err := repo.List(ctx, query)
		if err != nil {
			return err
		}
		for _, instance := range page {
			if err := visit(instance); err != nil {
				return err
			}
			query.AfterID = instance.ID
		}
		if len(page) < query.Limit {
			return nil
		}
	}
}

func monthlyResumeEffects(
	state *bootState,
	repo *globaldb.InstanceRepo,
	manager *session.Manager,
) func(context.Context, string, string) error {
	return func(ctx context.Context, profile, scope string) error {
		manager.RecoverDeliveryChecks()
		state.notifyApprovalWake()
		state.standingContext.forgetRosters()
		var failures []error
		wake := func(instance agentinstance.Instance) error {
			manager.PublishInstanceCatalogChanged(instance.ProfileID, instance.WorkspaceID, instance.ID)
			if instance.State == instanceStateActive {
				if err := releaseInstanceInputs(ctx, state, repo, instance); err != nil {
					failures = append(failures, err)
				}
			}
			return nil
		}
		if scope == agentinstance.GlobalBudgetScope {
			query := agentinstance.ListQuery{ProfileID: profile, AllWorkspaces: true, Limit: 100}
			err := visitBudgetInstances(ctx, repo, query, wake)
			return errors.Join(append(failures, err)...)
		}
		instance, err := repo.Get(ctx, scope)
		if err != nil {
			return err
		}
		if instance.ProfileID != profile {
			return agentinstance.ErrScopeMismatch
		}
		if err := wake(instance); err != nil {
			failures = append(failures, err)
		}
		return errors.Join(failures...)
	}
}
