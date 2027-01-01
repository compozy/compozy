package daemon

import (
	"context"
	"errors"
	"fmt"

	automationpkg "github.com/compozy/compozy/internal/automation"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/resources"
	"github.com/jonboulle/clockwork"
)

// WithAutomationSchedulerClock sets the clock for scheduled automation.
func WithAutomationSchedulerClock(clock clockwork.Clock) Option {
	return func(d *Daemon) { d.automationClock = clock }
}

func (d *Daemon) bootAutomation(ctx context.Context, state *bootState, cleanup *bootCleanup) error {
	if state == nil {
		return nil
	}
	if !state.cfg.Automation.Enabled {
		state.logger.Info("daemon: automation disabled")
		return nil
	}

	store, ok := state.registry.(automationpkg.Store)
	if !ok {
		return errors.New("daemon: global registry does not implement automation store")
	}
	if d.newAutomationManager == nil {
		return errors.New("daemon: automation manager factory is required")
	}

	manager, err := d.newAutomationManager(d.automationManagerDependencies(state, store))
	if err != nil {
		return fmt.Errorf("daemon: create automation manager: %w", err)
	}
	if manager == nil {
		return errors.New("daemon: automation manager factory returned nil")
	}
	d.bindActRuntime(state, manager)
	if err := manager.Start(ctx); err != nil {
		return fmt.Errorf("daemon: start automation manager: %w", err)
	}

	cleanup.add(func(ctx context.Context) error {
		return manager.Shutdown(ctx)
	})
	wireAutomationObservers(state, manager)
	state.automation = manager
	state.deps.Automation = manager
	return nil
}

func (d *Daemon) automationManagerDependencies(
	state *bootState,
	store automationpkg.Store,
) automationManagerDeps {
	var waitForSignIn func(context.Context) error
	if service := state.runtimeWorkers.account; service != nil {
		waitForSignIn = service.WaitForWorkAdmission
	}
	var checks automationpkg.Prechecker
	if repo, ok := store.(automationpkg.PositionStore); ok {
		settings := func() compozyconfig.AutomationPrechecks {
			cfg := state.currentConfig().Automation.Prechecks
			if cfg == (compozyconfig.AutomationPrechecks{}) {
				return compozyconfig.DefaultAutomationPrechecks()
			}
			return cfg
		}
		checks = &automationpkg.SourceChecks{
			Store: repo,
			Slots: make(chan struct{}, settings().MaxConcurrent),
			Templates: d.automationTemplateCatalog(
				state,
			),
			Read:     d.automationSourceReader(state),
			Settings: settings,
			Now:      d.now,
		}
	}
	return automationManagerDeps{
		Prechecker:        checks,
		InstanceEvents:    automationInstanceEventSink(state),
		Store:             store,
		Sessions:          state.sessions,
		WorkspaceResolver: state.workspaceResolver,
		Config:            resolvedAutomationConfig(&state.cfg),
		Hooks:             state.hooks,
		WebhookSecrets:    state.providerVault,
		Logger:            state.logger.With("component", "automation"),
		WaitForSignIn:     waitForSignIn,

		ResourceStore:     resourceRawStore(state.resourceKernel),
		ResourceCodecs:    state.resourceCodecs,
		LoopCatalog:       state.loopCatalog,
		ToolRegistry:      state.deps.ToolRegistry,
		LoopInputEntities: daemonLoopInputEntityCatalog{state: state},
		Profiles:          state.profiles,
		LoopRuntimeCatalog: loopRuntimeCatalogFactory{
			homePaths: d.homePaths, workspaceResolver: state.workspaceResolver,
		},
		ResourceTrigger: func(ctx context.Context, kind resources.ResourceKind, reason resources.ReconcileReason) error {
			if state.resourceReconcile == nil {
				return nil
			}
			_, err := state.resourceReconcile.Trigger(ctx, kind, reason)
			return err
		},
	}
}

func wireAutomationObservers(state *bootState, manager automationRuntime) {
	if state.lifecycleObservers != nil {
		state.lifecycleObservers.Add(manager.SessionObserver())
	}
	if state.hookRunObservers != nil {
		state.hookRunObservers.Add(manager.HookTelemetrySink())
	}
}

// resolvedAutomationConfig fills the schedule zone an unset automation.timezone inherits.
func resolvedAutomationConfig(cfg *compozyconfig.Config) compozyconfig.AutomationConfig {
	automation := cfg.Automation
	automation.Timezone = cfg.AutomationTimezone()
	return automation
}

// userTimezone reads the user zone from the active config.
func (s *bootState) userTimezone() string { return s.currentConfig().UserTimezone() }
