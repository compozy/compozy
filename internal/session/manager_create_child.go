package session

import (
	"context"
	"fmt"
	"slices"

	"github.com/compozy/compozy/internal/modelcatalog"
)

// HasInstanceCeiling reports whether the current session belongs to an instance lineage.
func (m *Manager) HasInstanceCeiling(ctx context.Context, sessionID, instanceID string) (bool, error) {
	if instanceID != "" {
		return true, nil
	}
	if m.instanceCeiling == nil {
		return false, nil
	}
	ceiling, err := m.instanceCeiling(ctx, sessionID, instanceID)
	return ceiling != nil, err
}

// ValidateChildRuntime checks a proposed explicit selection before provisioning a checkout.
func (m *Manager) ValidateChildRuntime(ctx context.Context, opts *CreateOpts) error {
	spec, err := m.resolveCreateStartSpec(ctx, opts)
	if err != nil {
		return err
	}
	runtime, err := m.resolveAcceptedStartRuntime(ctx, &spec)
	if err != nil {
		return err
	}
	provider := runtime.agent.RuntimeProvider
	if spec.model == "" || provider == cursorRuntimeProvider || provider == runtimeProviderClaude {
		return nil
	}
	if m.modelCatalog == nil {
		return fmt.Errorf("session: model catalog is unavailable for provider %q", runtime.agent.Provider)
	}
	models, err := m.modelCatalog.ListModels(ctx, modelcatalog.ListOptions{
		ProviderID:       runtime.agent.Provider,
		ExecutionContext: modelCatalogExecutionContext(spec.profileID, spec.workspace.ID),
		View:             modelcatalog.CatalogViewAll,
	})
	if err != nil {
		return err
	}
	if slices.ContainsFunc(models, func(model modelcatalog.Model) bool {
		return model.ProviderID == runtime.agent.Provider && model.ModelID == spec.model &&
			model.AvailabilityState != modelcatalog.AvailabilityStateUnavailableLive &&
			model.AvailabilityState != modelcatalog.AvailabilityStateUnavailableStale
	}) {
		return nil
	}
	return fmt.Errorf("session: model %q is unavailable for provider %q", spec.model, runtime.agent.Provider)
}
