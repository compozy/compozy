package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/modelcatalog"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

type modelCatalogMergeOptionsUpdater interface {
	UpdateMergeOptions(options modelcatalog.MergeOptions)
}

type modelCatalogGenerationService interface {
	NewRefreshPlan() (*modelcatalog.RefreshPlan, error)
	CommitRefreshPlan(ctx context.Context, plan *modelcatalog.RefreshPlan) error
}

func (r *modelCatalogRuntime) ReconcileConfig(ctx context.Context, cfg *compozyconfig.Config) error {
	if r == nil || r.service == nil || r.configSource == nil {
		return errors.New("daemon: model catalog config source is unavailable")
	}
	if ctx == nil {
		return errors.New("daemon: model catalog config reconciliation context is required")
	}
	release, err := r.generationGate.lock(ctx, false)
	if err != nil {
		return fmt.Errorf("daemon: wait to reconcile model catalog generation: %w", err)
	}
	defer release()
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("daemon: reconcile model catalog generation canceled: %w", err)
	}
	generationCtx, cancelGeneration := context.WithCancel(ctx)
	stopRootCancel := context.AfterFunc(r.ctx, cancelGeneration)
	defer func() {
		stopRootCancel()
		cancelGeneration()
	}()

	generation, err := r.stageModelCatalogGeneration(generationCtx, cfg)
	if err != nil {
		return err
	}
	if err := generationCtx.Err(); err != nil {
		return fmt.Errorf("daemon: reconcile model catalog generation canceled before publication: %w", err)
	}
	if err := generation.service.CommitRefreshPlan(generationCtx, generation.plan); err != nil {
		return fmt.Errorf("daemon: publish model catalog generation: %w", err)
	}
	r.publishModelCatalogGeneration(generation)
	return nil
}

func recordedLiveRefreshFailure(statuses []modelcatalog.SourceStatus, providerID string) bool {
	sourceID := modelcatalog.SourceKindProviderLiveID(providerID)
	for _, status := range statuses {
		if status.ProviderID == providerID &&
			status.SourceID == sourceID &&
			status.RefreshState == modelcatalog.RefreshStateFailed {
			return true
		}
	}
	return false
}

func (r *modelCatalogRuntime) refreshTimeout(providerID string) time.Duration {
	timeout := r.timeout
	r.liveSourcesMu.RLock()
	defer r.liveSourcesMu.RUnlock()
	for id, source := range r.liveSources {
		if providerID == "" || id == providerID {
			timeout += source.DiscoveryTimeout()
		}
	}
	return timeout
}

func (d *Daemon) modelCatalogLiveSources(
	state *bootState,
	providers map[string]compozyconfig.ProviderConfig,
	timeout time.Duration,
) ([]modelcatalog.Source, error) {
	return modelcatalog.NewLiveProviderSources(&modelcatalog.LiveProviderSourcesConfig{
		Providers: providers, HomePaths: d.homePaths, BaseEnv: os.Environ(),
		WorkspaceDir: func(ctx context.Context, id string) (string, error) {
			if state == nil || state.workspaceResolver == nil {
				return "", errors.New("daemon: catalog workspace resolver is unavailable")
			}
			ws, err := state.workspaceResolver.ResolveRegistration(ctx, id)
			if err != nil {
				return "", err
			}
			if ws.ID != id {
				return "", fmt.Errorf(
					"daemon: catalog workspace identity changed: %w",
					workspacepkg.ErrWorkspaceNotFound,
				)
			}
			return ws.RootDir, nil
		},
		ProfileNames:   bootProfileNameResolver{state: state},
		SecretResolver: d.modelCatalogSecretResolver(state), DefaultTimeout: timeout,
		CredentialSlots: newModelCatalogCredentialSlots(state),
	})
}
