package daemon

import (
	"context"
	"fmt"
)

func (d *Daemon) bootRuntimeServices(
	ctx context.Context,
	state *bootState,
	cleanup *bootCleanup,
) error {
	state.notifier = newHooksNotifier(state.logger, d.now)
	if writer, ok := state.registry.(caseTrackingWriter); ok {
		state.notifier.caseWriter = writer
		state.notifier.caseTask = pickCaseLine(state)
	}
	if err := d.bootRuntimeMemoryMonitor(ctx, state, cleanup); err != nil {
		return err
	}
	if err := d.bootHostLoadMonitor(ctx, state, cleanup); err != nil {
		return err
	}
	if err := d.bootProcessRegistry(ctx, state); err != nil {
		return err
	}
	if err := d.bootTerminal(ctx, state, cleanup); err != nil {
		return err
	}
	if err := d.bootToolArtifacts(ctx, state, cleanup); err != nil {
		return err
	}
	if err := recoverProfiles(ctx, state); err != nil {
		return err
	}
	providerVault, err := d.buildProviderVault(state)
	if err != nil {
		return err
	}
	state.providerVault = providerVault
	// Model probes and sessions both launch adapters.
	d.bootProviderAdapters(state, cleanup)
	d.bootProviderProxy(ctx, state, cleanup)
	if err := d.bootModelCatalog(ctx, state, cleanup); err != nil {
		return err
	}
	if err := d.bootProviderUsage(ctx, state, cleanup); err != nil {
		return err
	}
	if err := d.bootMarketplace(ctx, state, cleanup); err != nil {
		return err
	}
	state.componentLifetimeID = newComponentLifetimeID()
	hostedMCP, err := d.buildHostedMCPService(state)
	if err != nil {
		return err
	}
	state.hostedMCP = hostedMCP

	if err := d.bootRuntimeResourceGraph(state); err != nil {
		return err
	}
	initializeRoleResolver(state)
	if err := d.bootSessionRuntime(ctx, state, cleanup); err != nil {
		return err
	}
	d.bindProviderProxySubscribers(state, cleanup)
	state.runtimeWorkers.runtimeMemory.bindSessionMemory(state.sessions, state.hostedMCP)
	// Login recovery publishes attention changes through the session manager.
	d.reconcileBrowserTabs(ctx, state)
	state.runtimeWorkers.archivedTerminals = attachArchivedSessionTerminals(ctx, state)
	cleanup.add(func(cleanupCtx context.Context) error {
		return stopOwnedWorker(cleanupCtx, archivedTerminalsLabel, state.runtimeWorkers.archivedTerminals)
	})
	if err := d.bootRemoteHost(ctx, state, cleanup); err != nil {
		return err
	}
	d.bootComputers(ctx, state, cleanup)
	return nil
}

func (d *Daemon) bootRuntimeMemoryMonitor(
	ctx context.Context,
	state *bootState,
	cleanup *bootCleanup,
) error {
	monitor := newRuntimeMemoryMonitor(
		state.cfg.Daemon.MemoryReportInterval,
		state.startedAt,
		state.logger,
		func(options *runtimeMemoryMonitorOptions) { options.now = d.now },
	)
	if err := monitor.Start(ctx); err != nil {
		return fmt.Errorf("daemon: start runtime memory monitor: %w", err)
	}
	cleanup.add(monitor.Shutdown)
	state.runtimeWorkers.runtimeMemory = monitor
	return nil
}
