package daemon

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/observe"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

type usageLedgerLender interface {
	BorrowEventWindowReader(
		context.Context, store.SessionDBOwner,
	) (reader store.EventWindowReader, release func() error, ok bool)
}

var _ usageLedgerLender = (*session.Manager)(nil)

func (d *Daemon) applyObserverFactoryDefault() {
	if d.newObserver != nil {
		return
	}
	d.newObserver = func(ctx context.Context, deps RuntimeDeps) (Observer, error) {
		source, ok := deps.Sessions.(observe.SessionSource)
		if !ok {
			return nil, errors.New("daemon: session manager does not implement observe session source")
		}
		configState := deps.AgentProbeConfig
		if configState == nil {
			configState = newAgentProbeConfigState(&deps.Config)
		}
		activeConfig, _ := configState.Snapshot()
		opts := []observe.Option{
			observe.WithRegistry(deps.Registry),
			observe.WithHomePaths(deps.HomePaths),
			observe.WithSessionSource(source),
			observe.WithAgentResolver(deps.AgentResolver),
			observe.WithCostCatalog(deps.ModelCatalog),
			observe.WithWorkspaceResolver(deps.WorkspaceResolver),
			observe.WithLogger(deps.Logger),
			observe.WithStartTime(deps.StartedAt),
			observe.WithObservabilityConfig(deps.Config.Observability),
			observe.WithEventMetrics(eventMetrics{}),
			observe.WithAgentProbeSource(
				agentProbeTargetSource(configState, deps.AgentCatalog, deps.Logger),
				activeConfig.Observability.AgentProbeTimeoutOrDefault(),
			),
		}
		if lender, ok := deps.Sessions.(usageLedgerLender); ok {
			opts = append(opts, observe.WithUsageLedgerLender(lender.BorrowEventWindowReader))
		}
		return observe.New(ctx, opts...)
	}
}
