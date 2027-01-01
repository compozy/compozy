package daemon

import (
	"context"
	"errors"
	"fmt"
	"strings"

	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/observe"
	"github.com/compozy/compozy/internal/resources"
	settingspkg "github.com/compozy/compozy/internal/settings"
)

func (d *Daemon) bootHooks(ctx context.Context, state *bootState, cleanup *bootCleanup) error {
	if state == nil {
		return errors.New("daemon: hook boot state is required")
	}

	state.heldSources = newHeldSourceTracker(state.logger, d.now, heldLayerFiles(d.homePaths.HomeDir)...)
	nativeDecls, nativeExecutors := d.initializeHookObservers(state)
	providers := d.hookBindingProviders(state, nativeDecls)
	hooks := hookspkg.NewHooks(d.hookRuntimeOptions(state, nativeExecutors)...)
	hookBindings, err := d.newHookBindingPublisher(state, hooks, providers)
	if err != nil {
		hooks.Close()
		return err
	}
	bindings := hookBindings
	hookBindings = hookBindingPublisherFunc(func(ctx context.Context) error {
		if err := bindings.Sync(ctx); err != nil {
			return err
		}
		if state.browser != nil && state.hookDispatcher != nil {
			return settingspkg.CompleteProjectHookPublication(ctx, func() error {
				return state.browser.RefreshDesktopPolicy(ctx)
			})
		}
		return nil
	})
	if err := hookBindings.Sync(ctx); err != nil {
		hooks.Close()
		return fmt.Errorf("daemon: sync hook bindings: %w", err)
	}
	if hookAwareObserver, ok := state.observer.(interface {
		AttachHooks(observe.HookCatalogSource)
	}); ok {
		hookAwareObserver.AttachHooks(projectHookCatalog{Hooks: hooks, state: state})
	}
	state.notifier.setRuntime(hooks, state.observer, state.registry)
	cleanup.add(func(context.Context) error {
		hooks.Close()
		return nil
	})

	state.hooks = hooks
	state.hookDispatcher = hooks
	state.hookBindings = hookBindings
	attachTerminalHookBridge(state.terminals, hooks, state.logger)
	state.runtimeWorkers.terminalWindows = attachTerminalWindowBridge(
		ctx,
		state.terminals,
		state.windowManagers,
		state.logger,
	)
	cleanup.add(func(cleanupCtx context.Context) error {
		return stopOwnedWorker(cleanupCtx, "terminal window retirement", state.runtimeWorkers.terminalWindows)
	})
	if state.windowManagers != nil {
		if err := state.windowManagers.reconcileBootTerminalRecords(ctx, state.terminals); err != nil {
			return fmt.Errorf("daemon: reconcile stale terminal windows: %w", err)
		}
		if err := state.windowManagers.ReconcileStaleBindings(ctx); err != nil {
			return fmt.Errorf("daemon: reconcile stale window bindings: %w", err)
		}
	}
	return nil
}

func (d *Daemon) hookBindingProviders(
	state *bootState,
	nativeDecls []hookspkg.HookDecl,
) []hookBindingDeclarationProvider {
	var profiles extensionProfileCatalog
	if state.profiles != nil {
		profiles = state.profiles
	}
	return []hookBindingDeclarationProvider{
		completeHookDeclarations(func(context.Context) ([]hookspkg.HookDecl, error) {
			return hookCloneDeclarations(nativeDecls), nil
		}),
		workspaceDeclarationProvider(
			state.skillsRegistry,
			state.registry,
			state.workspaceResolver,
			profiles,
			state.cfg.Skills.AllowedMarketplaceHooks,
			state.logger,
		),
		completeHookDeclarations(extensionDeclarationProvider(state.currentExtensionRuntime, profiles)),
	}
}

func (d *Daemon) hookRuntimeOptions(
	state *bootState,
	nativeExecutors map[string]hookspkg.Executor,
) []hookspkg.Option {
	return []hookspkg.Option{
		hookspkg.WithLogger(state.logger),
		hookspkg.WithNow(d.now),
		hookspkg.WithDebugPatchAudit(strings.EqualFold(state.cfg.Log.Level, "debug")),
		hookspkg.WithExecutorResolver(daemonExecutorResolverWithSecrets(
			nativeExecutors,
			state.providerVault,
			state.processRegistry,
		)),
		hookspkg.WithTelemetrySink(state.hookTelemetrySinks),
		hookspkg.WithHookRunObserver(state.hookRunObservers),
		hookspkg.WithDispatchTracer(traceHookDispatch),
	}
}

func (d *Daemon) newHookBindingPublisher(
	state *bootState,
	hooks *hookspkg.Hooks,
	providers []hookBindingDeclarationProvider,
) (hookBindingPublisher, error) {
	hookBindings := hookBindingPublisher(
		hookBindingPublisherFunc(func(reloadCtx context.Context) error {
			decls, err := chainDeclarationProviders(providers...)(reloadCtx)
			if err != nil {
				return err
			}
			nextState, err := hooks.BuildBindingState(decls)
			if err != nil {
				return err
			}
			return hooks.ApplyBindingState(nextState, 0)
		}),
	)
	if state.resourceKernel == nil || state.resourceCodecs == nil {
		return hookBindings, nil
	}

	hookCodec, err := resources.ResolveCodec[hookspkg.HookDecl](
		state.resourceCodecs,
		hookBindingResourceKind,
	)
	if err != nil {
		return nil, fmt.Errorf("daemon: resolve hook binding codec: %w", err)
	}
	hookStore, err := newHookBindingStore(state.resourceKernel, hookCodec)
	if err != nil {
		return nil, fmt.Errorf("daemon: create hook binding store: %w", err)
	}
	publisher := newHookBindingSourceSyncer(
		hookStore,
		hookCodec,
		hookBindingSyncActor(),
		state.logger,
		state.triggerHookReconcile,
		providers...,
	)
	if syncer, ok := publisher.(*hookBindingSourceSyncer); ok {
		syncer.held = state.heldSources
	}
	return publisher, nil
}

func (s *bootState) triggerHookReconcile(
	ctx context.Context,
	kind resources.ResourceKind,
	reason resources.ReconcileReason,
) error {
	_, changingConsent := ctx.Value(hookConsentChangeKey{}).(hookConsentChange)
	if s.resourceReconcile == nil {
		if changingConsent {
			return errors.New("daemon: hook reconciliation is unavailable")
		}
		return nil
	}
	ticket, err := s.resourceReconcile.Trigger(ctx, kind, reason)
	if err != nil || !changingConsent {
		return err
	}
	return settingspkg.CompleteProjectHookPublication(ctx, func() error {
		return s.resourceReconcile.WaitForIdle(ctx, ticket)
	})
}
