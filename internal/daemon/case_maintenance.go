package daemon

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/cases"
)

func maintainCases(ctx context.Context, state *bootState, now time.Time) (bool, error) {
	provider, ok := state.registry.(interface{ CaseLedger() cases.Ledger })
	if !ok {
		return true, nil
	}
	service := cases.NewService(provider.CaseLedger(), cases.WithClock(func() time.Time { return now }))
	var repairErr error
	if maintainer, ok := provider.CaseLedger().(interface {
		Maintain(context.Context, int) error
	}); ok {
		repairErr = maintainer.Maintain(ctx, 100)
	}
	refreshErr := service.Refresh(ctx, 100)
	var healthErr error
	complete := true
	var progressErr error
	if progress, ok := provider.CaseLedger().(interface {
		BackfillComplete(context.Context) (bool, error)
	}); ok {
		complete, progressErr = progress.BackfillComplete(ctx)
	}
	if health, ok := provider.CaseLedger().(interface {
		Health(context.Context) (cases.Health, error)
	}); ok {
		_, healthErr = health.Health(ctx)
	}
	_, sweepErr := service.Sweep(ctx, state.currentConfig().Cases.Retention)
	return complete, errors.Join(repairErr, refreshErr, sweepErr, healthErr, progressErr)
}
