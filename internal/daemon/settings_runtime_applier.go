package daemon

import (
	"context"
	"errors"
	"log/slog"
	"reflect"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/deadentity"
	compozylogger "github.com/compozy/compozy/internal/logger"
	"github.com/compozy/compozy/internal/providers"
	settingspkg "github.com/compozy/compozy/internal/settings"
	"github.com/compozy/compozy/internal/worktree"
)

type daemonSettingsRuntimeApplier struct {
	daemon *Daemon
	state  *bootState
}

func (a daemonSettingsRuntimeApplier) ApplyActiveConfig(
	ctx context.Context,
	snap *compozyconfig.Config,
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

	level, failure := a.logLevelForApply(previous.Log.Level, next.Log.Level)
	if failure != nil {
		return []settingspkg.ApplyFailure{*failure}
	}
	failures := a.applyRuntimeDependencies(ctx, &previous, &next)
	if len(failures) > 0 {
		return a.rollbackRuntimeDependencies(ctx, &previous, &next, failures)
	}
	nextLoopTargetHealth, failure := a.prepareLoopTargetHealthConfigChange(&previous, &next)
	if failure != nil {
		return a.rollbackRuntimeDependencies(ctx, &previous, &next, []settingspkg.ApplyFailure{*failure})
	}
	if failure := a.applyAttentionConfigChange(&previous, &next); failure != nil {
		return a.rollbackRuntimeDependencies(ctx, &previous, &next, []settingspkg.ApplyFailure{*failure})
	}
	if failures := a.applySkillSourceConfigChange(ctx, &previous, &next); len(failures) > 0 {
		if rollback := a.applyAttentionConfigChange(&next, &previous); rollback != nil {
			failures = append(failures, *rollback)
		}
		return a.rollbackRuntimeDependencies(ctx, &previous, &next, failures)
	}
	if failure := a.applyProviderProxyConfigChange(ctx, &previous, &next); failure != nil {
		return a.rollbackProviderProxyFailure(ctx, &previous, &next, *failure)
	}

	var nextBrowser *browserSnapshot
	if a.state.browser != nil {
		nextBrowser = a.state.browser.settings.prepare(next.Browser)
	}
	preStarter, worktrees := a.commitActiveConfigSnapshot(&next, nextBrowser, nextLoopTargetHealth, level)
	if a.state.agentProbeConfig != nil {
		a.state.agentProbeConfig.Update(&next)
	}
	// Drop cached workspace overlays so role and status resolution sees the applied global config.
	if a.state.workspaceResolver != nil {
		a.state.workspaceResolver.InvalidateAll()
	}
	a.refreshFallbackRoutes(&previous, &next)
	if worktrees != nil {
		worktrees.Reconfigure(next.Worktrees, next.Worktrees.ResolveRoot(a.daemon.homePaths))
	}

	if preStarter != nil {
		preStarter.Clear()
	}
	a.refreshProviderSettings(ctx, &previous, &next)
	if a.state.toolProjectionEpoch != nil {
		a.state.toolProjectionEpoch.Advance()
	}
	a.state.signalMCPCatalogRefresh()
	a.recoverHeartbeatConfig(ctx, &previous, &next)
	return nil
}

func (a daemonSettingsRuntimeApplier) refreshFallbackRoutes(previous, next *compozyconfig.Config) {
	if !reflect.DeepEqual(previous.Agents, next.Agents) || !reflect.DeepEqual(previous.Providers, next.Providers) ||
		previous.Session.ProviderFallback != next.Session.ProviderFallback {
		if manager, ok := a.daemon.sessions.(interface{ FallbackRoutesChanged() }); ok {
			manager.FallbackRoutesChanged()
		}
	}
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

func (a daemonSettingsRuntimeApplier) commitActiveConfigSnapshot(
	next *compozyconfig.Config,
	nextBrowser *browserSnapshot,
	nextLoopTargetHealth *deadentity.Service,
	level slog.Level,
) (*providers.PreStarter, *worktree.Service) {
	a.daemon.mu.Lock()
	defer a.daemon.mu.Unlock()
	if nextBrowser != nil {
		a.state.browser.settings.active.Store(nextBrowser)
	}
	if nextLoopTargetHealth != nil {
		a.state.loopTargetHealth.Swap(nextLoopTargetHealth)
	}
	if a.state.logLevel != nil {
		a.state.logLevel.Set(level)
	}
	changedApps := a.state.nativeApps != nil && a.state.currentConfig().NativeApps != next.NativeApps
	a.state.activeCfg.Store(next)
	if changedApps {
		a.state.nativeApps.Reset()
	}
	a.daemon.config = *next
	a.daemon.localComputers.Store(new(next.Computers))
	return a.daemon.providerPreStarter, a.state.worktrees
}

func (a daemonSettingsRuntimeApplier) applyProviderProxyConfigChange(
	ctx context.Context,
	previous *compozyconfig.Config,
	next *compozyconfig.Config,
) *settingspkg.ApplyFailure {
	if a.state.providerProxy == nil || !providerProxyConfigChanged(previous, next) {
		return nil
	}
	recheck := !reflect.DeepEqual(previous.ProviderProxy, next.ProviderProxy)
	if err := a.state.providerProxy.Apply(ctx, next, recheck); err != nil {
		failure := configApplyFailure("provider_proxy", "Provider proxy sync failed", err)
		return &failure
	}
	return nil
}

func (a daemonSettingsRuntimeApplier) rollbackProviderProxyFailure(
	ctx context.Context,
	previous *compozyconfig.Config,
	next *compozyconfig.Config,
	failure settingspkg.ApplyFailure,
) []settingspkg.ApplyFailure {
	failures := []settingspkg.ApplyFailure{failure}
	rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), a.daemon.proxyCleanupTimeout())
	defer cancel()
	if rollback := a.applySkillSourceConfigChange(rollbackCtx, next, previous); len(rollback) > 0 {
		failures = append(failures, rollback...)
	}
	if rollback := a.applyAttentionConfigChange(next, previous); rollback != nil {
		failures = append(failures, *rollback)
	}
	return a.rollbackRuntimeDependencies(rollbackCtx, previous, next, failures)
}

func providerProxyConfigChanged(previous, next *compozyconfig.Config) bool {
	if previous == nil || next == nil {
		return previous != next
	}
	return !reflect.DeepEqual(previous.ProviderProxy, next.ProviderProxy) ||
		!reflect.DeepEqual(previous.Providers, next.Providers)
}

func (a daemonSettingsRuntimeApplier) refreshProviderSettings(
	ctx context.Context, previous, next *compozyconfig.Config,
) {
	if a.state.providerProxy != nil && providerProxyConfigChanged(previous, next) && a.state.providerUsage != nil {
		a.state.providerUsage.NotifyProxyChanged(ctx)
	}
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
	if active, ok := a.state.deps.Settings.(interface {
		ActiveConfig(context.Context) (compozyconfig.Config, error)
	}); ok {
		return active.ActiveConfig(ctx)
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
