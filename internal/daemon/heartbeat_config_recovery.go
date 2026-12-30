package daemon

import (
	"context"
	"reflect"
	"slices"
	"sync"

	compozyconfig "github.com/compozy/compozy/internal/config"

	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/modelcatalog"
)

func bindCheckConfigRecovery(state *bootState, checks *heartbeat.CheckService) {
	catalog := state.modelCatalog
	if catalog == nil {
		return
	}
	catalog.afterRefreshMu.Lock()
	defer catalog.afterRefreshMu.Unlock()
	catalog.afterRefresh = func(ctx context.Context, opts modelcatalog.RefreshOptions) {
		// The refresh owns the generation gate. Read its service only for a matching candidate.
		loadModels := sync.OnceValues(func() ([]modelcatalog.Model, error) {
			return catalog.service.ListModels(ctx, modelcatalog.ListOptions{
				ProviderID: opts.ProviderID, ExecutionContext: opts.ExecutionContext,
				SourceContexts: opts.SourceContexts, View: modelcatalog.CatalogViewAll,
				SkipRefreshIfEmpty: true,
			})
		})
		err := checks.RecoverConfiguration(ctx, func(target heartbeat.CheckTarget) (bool, error) {
			scope := opts.ExecutionContext
			if scope.ProfileID != target.Instance.ProfileID || scope.WorkspaceID != target.Instance.WorkspaceID {
				return false, nil
			}
			models, err := loadModels()
			if err != nil {
				return false, err
			}
			return slices.ContainsFunc(models, func(model modelcatalog.Model) bool {
				return model.ProviderID == target.TriageProvider && model.ModelID == target.TriageModel &&
					model.AvailabilityState == modelcatalog.AvailabilityStateAvailableLive && !model.Stale
			}), nil
		})
		if err != nil {
			state.logger.ErrorContext(ctx, "daemon: recover checks after model refresh", "error", err)
		}
	}
}

func (r *modelCatalogRuntime) notifyCheckConfigRecovery(
	ctx context.Context,
	opts modelcatalog.RefreshOptions,
	err error,
) {
	r.afterRefreshMu.RLock()
	callback := r.afterRefresh
	r.afterRefreshMu.RUnlock()
	if err == nil && callback != nil {
		callback(ctx, opts)
	}
}

func (a daemonSettingsRuntimeApplier) recoverHeartbeatConfig(
	ctx context.Context,
	previous, next *compozyconfig.Config,
) {
	// Infrequent config application compares values rather than cloned pointer identities.
	if !reflect.DeepEqual(previous.Roles.Background, next.Roles.Background) ||
		previous.Defaults != next.Defaults || !reflect.DeepEqual(previous.Agents, next.Agents) ||
		!reflect.DeepEqual(previous.Providers, next.Providers) {
		if checks := a.state.currentProactiveChecks(); checks != nil {
			if err := checks.RecoverConfiguration(ctx, nil); err != nil {
				a.state.logger.ErrorContext(ctx, "daemon: recover config rejected checks", "error", err)
			}
		}
	}
}
