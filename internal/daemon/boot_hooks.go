package daemon

import (
	"context"
	"errors"
	"fmt"
	"strings"

	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/observe"
	"github.com/compozy/compozy/internal/resources"
	"github.com/compozy/compozy/internal/store"
)

func (d *Daemon) bootHooks(ctx context.Context, state *bootState, cleanup *bootCleanup) error {
	if state == nil {
		return errors.New("daemon: hook boot state is required")
	}

	nativeDecls, nativeExecutors := d.initializeHookObservers(state)
	providers := d.hookBindingProviders(state, nativeDecls)
	hooks := hookspkg.NewHooks(d.hookRuntimeOptions(state, nativeExecutors)...)
	hookBindings, err := d.newHookBindingPublisher(state, hooks, providers)
	if err != nil {
		hooks.Close()
		return err
	}
	if err := hookBindings.Sync(ctx); err != nil {
		hooks.Close()
		return fmt.Errorf("daemon: sync hook bindings: %w", err)
	}
	if hookAwareObserver, ok := state.observer.(interface {
		AttachHooks(observe.HookCatalogSource)
	}); ok {
		hookAwareObserver.AttachHooks(hooks)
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
		if err := state.windowManagers.reconcileBootTerminals(ctx); err != nil {
			return fmt.Errorf("daemon: reconcile stale terminal windows: %w", err)
		}
		if err := state.windowManagers.ReconcileStaleBindings(ctx); err != nil {
			return fmt.Errorf("daemon: reconcile stale window bindings: %w", err)
		}
	}
	if readiness, ok := state.sessionWindowReconciler.(interface{ SetReady() }); ok {
		readiness.SetReady()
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
		func(context.Context) ([]hookspkg.HookDecl, error) {
			return hookCloneDeclarations(nativeDecls), nil
		},
		workspaceDeclarationProvider(
			state.skillsRegistry,
			state.registry,
			state.workspaceResolver,
			state.cfg.Skills.AllowedMarketplaceHooks,
			state.logger,
		),
		extensionDeclarationProvider(state.currentExtensionRuntime, profiles),
	}
}

func (d *Daemon) hookRuntimeOptions(
	state *bootState,
	nativeExecutors map[string]hookspkg.Executor,
) []hookspkg.Option {
	reader, _ := state.registry.(store.SessionAnnotationReader)
	return []hookspkg.Option{
		hookspkg.WithLogger(state.logger),
		hookspkg.WithAnnotationOwner(func(ctx context.Context, session hookspkg.SessionContext) (string, error) {
			if reader == nil {
				return "", errors.New("daemon: session annotation store is unavailable")
			}
			entries, err := reader.SessionAnnotationsByIDs(ctx, []string{session.SessionID})
			if err != nil {
				return "", err
			}
			entry, ok := entries[session.SessionID]
			if !ok {
				return "", nil
			}
			if entry.WorkspaceID != session.WorkspaceID || entry.ProfileID != session.ProfileID {
				return "", errors.New("daemon: session annotation scope changed")
			}
			return entry.Annotation.Namespace, nil
		}),
		hookspkg.WithNow(d.now),
		hookspkg.WithDebugPatchAudit(strings.EqualFold(state.cfg.Log.Level, "debug")),
		hookspkg.WithExecutorResolver(daemonExecutorResolverWithSecrets(
			nativeExecutors,
			state.providerVault,
			state.processRegistry,
		)),
		hookspkg.WithTelemetrySink(state.hookTelemetrySinks),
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
	return newHookBindingSourceSyncer(
		hookStore,
		hookCodec,
		hookBindingSyncActor(),
		state.logger,
		func(ctx context.Context, kind resources.ResourceKind, reason resources.ReconcileReason) error {
			if state.resourceReconcile == nil {
				return nil
			}
			_, err := state.resourceReconcile.Trigger(ctx, kind, reason)
			return err
		},
		providers...,
	), nil
}
