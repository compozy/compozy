package session

import (
	"context"
	"fmt"
	"slices"

	"github.com/compozy/compozy/internal/modelcatalog"
)

// ChildCeiling reads the current binding and the parent's persisted permissions.
func (m *Manager) ChildCeiling(ctx context.Context, id string) (*InstanceCeiling, error) {
	if m.instanceCeiling == nil {
		return nil, nil
	}
	return m.instanceCeiling(ctx, id, "")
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
