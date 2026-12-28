package daemon

import (
	"context"
	"errors"
	"log/slog"
	"reflect"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/deadentity"
	compozylogger "github.com/compozy/compozy/internal/logger"
	settingspkg "github.com/compozy/compozy/internal/settings"
)

type daemonSettingsRuntimeApplier struct {
	daemon *Daemon
	state  *bootState
}

func (a daemonSettingsRuntimeApplier) ApplyActiveConfig(
	ctx context.Context,
	snap *compozyconfig.Config,
	base *compozyconfig.Config,
) []settingspkg.ApplyFailure {
	if a.daemon == nil || a.state == nil || snap == nil {
		return nil
	}
	next := *snap
	previous, err := a.previousActiveConfig(ctx)
	if err != nil {
		failure := configApplyFailure("active_config", "Active config snapshot unavailable", err)
		return []settingspkg.ApplyFailure{failure}
	}
	previousGlobal := compozyconfig.CloneConfig(&a.state.profileFreeCfg)
	nextGlobal := &previousGlobal
	if base != nil {
		cloned := compozyconfig.CloneConfig(base)
		nextGlobal = &cloned
	}

	level, failure := a.logLevelForApply(previous.Log.Level, next.Log.Level)
	if failure != nil {
		return []settingspkg.ApplyFailure{*failure}
	}
	failures := a.applyRuntimeDependencies(ctx, &previous, &next, nextGlobal)
	if len(failures) > 0 {
		return a.rollbackRuntimeDependencies(ctx, &previous, &next, &previousGlobal, failures)
	}
	nextLoopTargetHealth, failure := a.prepareLoopTargetHealthConfigChange(&previous, &next)
	if failure != nil {
		return a.rollbackRuntimeDependencies(
			ctx, &previous, &next, &previousGlobal, []settingspkg.ApplyFailure{*failure},
		)
	}
	if failure := a.applyAttentionConfigChange(&previous, &next); failure != nil {
		return a.rollbackRuntimeDependencies(
			ctx, &previous, &next, &previousGlobal, []settingspkg.ApplyFailure{*failure},
		)
	}
	if failures := a.applySkillSourceConfigChangeWithRollback(ctx, &previous, &next, base); len(failures) > 0 {
		return a.rollbackRuntimeDependencies(ctx, &previous, &next, &previousGlobal, failures)
	}

	a.commitActiveConfig(ctx, &previous, &next, nextGlobal, level, nextLoopTargetHealth)
	return nil
}

func (a daemonSettingsRuntimeApplier) commitActiveConfig(
	ctx context.Context,
	previous *compozyconfig.Config,
	next *compozyconfig.Config,
	nextGlobal *compozyconfig.Config,
	level slog.Level,
	nextLoopTargetHealth *deadentity.Service,
) {
	var nextBrowser *browserSnapshot
	if a.state.browser != nil {
		nextBrowser = a.state.browser.settings.prepare(next.Browser)
	}
	a.daemon.mu.Lock()
	if nextBrowser != nil {
		a.state.browser.settings.active.Store(nextBrowser)
	}
	if nextLoopTargetHealth != nil {
		a.state.loopTargetHealth.Swap(nextLoopTargetHealth)
	}
	if a.state.logLevel != nil {
		a.state.logLevel.Set(level)
	}
	a.state.activeCfg.Store(next)
	a.state.profileFreeCfg = *nextGlobal
	a.daemon.config = *next
	a.daemon.localComputers.Store(new(next.Computers))
	preStarter := a.daemon.providerPreStarter
	worktrees := a.state.worktrees
	a.daemon.mu.Unlock()
	if a.state.agentProbeConfig != nil {
		a.state.agentProbeConfig.Update(next)
	}
	// Drop cached workspace overlays so role and status resolution sees the applied global config.
	if a.state.workspaceResolver != nil {
		a.state.workspaceResolver.InvalidateAll()
	}
	if worktrees != nil {
		worktrees.Reconfigure(next.Worktrees, next.Worktrees.ResolveRoot(a.daemon.homePaths))
	}
	if preStarter != nil {
		preStarter.Clear()
	}
	a.refreshProviderSettings(ctx, previous, next)
	if a.state.toolProjectionEpoch != nil {
		a.state.toolProjectionEpoch.Advance()
	}
	a.state.signalMCPCatalogRefresh()
	a.recoverHeartbeatConfig(ctx, previous, next)
}

func (a daemonSettingsRuntimeApplier) applySkillSourceConfigChangeWithRollback(
	ctx context.Context,
	previous *compozyconfig.Config,
	next *compozyconfig.Config,
	base *compozyconfig.Config,
) []settingspkg.ApplyFailure {
	failures := a.applySkillSourceConfigChange(ctx, previous, next, base)
	if len(failures) == 0 {
		return nil
	}
	if rollback := a.applyAttentionConfigChange(next, previous); rollback != nil {
		failures = append(failures, *rollback)
	}
	return failures
}

func (a daemonSettingsRuntimeApplier) logLevelForApply(previous, next string) (slog.Level, *settingspkg.ApplyFailure) {
	level, err := compozylogger.ParseLevel(next)
	if err != nil {
		failure := configApplyFailure("log", "Invalid log level", err)
		return 0, &failure
	}
	if a.state.logLevel == nil {
		current, err := compozylogger.ParseLevel(previous)
		if err != nil || current != level {
			failure := configApplyFailure("log", "Log level change unavailable",
				errors.New("the injected logger does not support live level changes"))
			return 0, &failure
		}
	}
	return level, nil
}

func (a daemonSettingsRuntimeApplier) refreshProviderSettings(
	ctx context.Context, previous, next *compozyconfig.Config,
) {
	a.daemon.providerAuthVerdicts.Forget(changedProviderNames(previous, next)...)
	if a.state.providerUsage != nil {
		a.state.providerUsage.ApplyConsent(ctx, previous.ProviderUsage, next.ProviderUsage)
	}
	if a.state.providerAdapters != nil {
		a.state.providerAdapters.SetAutoUpdate(next.ProviderAdapters.AutoUpdate)
	}
}

// previousActiveConfig uses the fully projected Settings snapshot, including user sidecars at boot.
func (a daemonSettingsRuntimeApplier) previousActiveConfig(ctx context.Context) (compozyconfig.Config, error) {
	if previous, ok := settingspkg.RuntimePreviousConfig(ctx); ok {
		return *previous, nil
	}
	if active, ok := a.state.deps.Settings.(interface {
		ReconciledConfig(context.Context) (compozyconfig.Config, error)
	}); ok {
		return active.ReconciledConfig(ctx)
	}
	return *a.state.currentConfig(), nil
}

func (a daemonSettingsRuntimeApplier) prepareLoopTargetHealthConfigChange(
	previous *compozyconfig.Config,
	next *compozyconfig.Config,
) (*deadentity.Service, *settingspkg.ApplyFailure) {
	if a.state.loopTargetHealth == nil || previous.Loops.Breaker == next.Loops.Breaker {
		return nil, nil
	}
	service, err := a.daemon.newLoopTargetHealthService(a.state, next.Loops.Breaker)
	if err == nil {
		return service, nil
	}
	failure := configApplyFailure(
		"loop_target_health",
		"Loop target breaker policy sync failed",
		err,
	)
	return nil, &failure
}

func marketplaceConfigChanged(previous, next *compozyconfig.Config) bool {
	// Configuration application is infrequent; deep comparison includes optional source choices
	// without treating cloned pointers as changes and replaying a stale snapshot over live sources.
	return !reflect.DeepEqual(previous.Marketplace, next.Marketplace)
}

func modelCatalogConfigChanged(previous, next *compozyconfig.Config) bool {
	if previous == nil || next == nil {
		return previous != next
	}
	return !reflect.DeepEqual(previous.Providers, next.Providers) ||
		!reflect.DeepEqual(previous.ModelCatalog, next.ModelCatalog)
}

func (a daemonSettingsRuntimeApplier) reconcileExtensionMarketplace(cfg *compozyconfig.Config) {
	if a.state == nil || cfg == nil {
		return
	}
	service, ok := a.state.deps.Extensions.(*daemonExtensionService)
	if !ok || service == nil {
		return
	}
	service.reconcileMarketplaceConfig(cfg.Extensions)
}
