package daemon

import (
	"context"
	"errors"
	"fmt"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	compozyconfig "github.com/compozy/compozy/internal/config"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func (n *daemonNativeTools) providerAdapterToolBindings() map[toolspkg.ToolID]nativeToolBinding {
	available := n.dependencyAvailability(func() bool { return n.deps.ProviderAdapters != nil })
	return map[toolspkg.ToolID]nativeToolBinding{
		toolspkg.ToolIDProviderAdapterStatus: {call: n.providerAdapterStatus, availability: available},
		toolspkg.ToolIDProviderAdapterManage: {call: n.providerAdapterManage, availability: available},
	}
}

func (n *daemonNativeTools) providerAdapterStatus(
	ctx context.Context, scope toolspkg.Scope, req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input struct {
		ProviderID string `json:"provider_id"`
	}
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	name, provider, err := n.managedAdapterProvider(ctx, scope, req.ToolID, input.ProviderID)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	return n.providerAdapterResult(req.ToolID, name, provider)
}

func (n *daemonNativeTools) providerAdapterManage(
	ctx context.Context, scope toolspkg.Scope, req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input struct {
		ProviderID string `json:"provider_id"`
		Action     string `json:"action"`
	}
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	name, provider, err := n.managedAdapterProvider(ctx, scope, req.ToolID, input.ProviderID)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	if n.deps.ProviderAdapters.ProviderAdapter(provider) == nil {
		return toolspkg.ToolResult{}, providerAdapterToolError(req.ToolID, core.ErrProviderAdapterNotManaged)
	}
	switch input.Action {
	case "check":
		err = n.deps.ProviderAdapters.CheckProviderAdapter(ctx, provider)
	case "update":
		err = n.deps.ProviderAdapters.UpdateProviderAdapter(provider)
	case "rollback":
		err = n.deps.ProviderAdapters.RollbackProviderAdapter(provider)
	default:
		return toolspkg.ToolResult{}, toolspkg.NewToolError(
			toolspkg.ErrorCodeInvalidInput, req.ToolID, "action must be check, update, or rollback",
			toolspkg.ErrToolInvalidInput, toolspkg.ReasonSchemaInvalid,
		)
	}
	if err != nil {
		return toolspkg.ToolResult{}, providerAdapterToolError(req.ToolID, err)
	}
	return n.providerAdapterResult(req.ToolID, name, provider)
}

// managedAdapterProvider resolves the provider that a session of the caller would start.
func (n *daemonNativeTools) managedAdapterProvider(
	ctx context.Context, scope toolspkg.Scope, id toolspkg.ToolID, reference string,
) (string, compozyconfig.ProviderConfig, error) {
	name := compozyconfig.CanonicalProviderName(reference)
	cfg, err := n.selectionConfig(ctx, scope)
	if err != nil {
		return "", compozyconfig.ProviderConfig{}, err
	}
	provider, err := cfg.ResolveProvider(name)
	if err != nil {
		return "", compozyconfig.ProviderConfig{}, toolspkg.NewToolError(
			toolspkg.ErrorCodeInvalidInput, id, fmt.Sprintf("provider %q is not available", name),
			fmt.Errorf("%w: %w", toolspkg.ErrToolInvalidInput, err), toolspkg.ReasonSchemaInvalid,
		)
	}
	return name, provider, nil
}

func (n *daemonNativeTools) providerAdapterResult(
	id toolspkg.ToolID, name string, provider compozyconfig.ProviderConfig,
) (toolspkg.ToolResult, error) {
	adapter := n.deps.ProviderAdapters.ProviderAdapter(provider)
	if adapter == nil {
		return toolspkg.ToolResult{}, providerAdapterToolError(id, core.ErrProviderAdapterNotManaged)
	}
	return structuredResult(
		contract.ProviderAdapterResponse{Provider: name, Adapter: *adapter},
		fmt.Sprintf("%s adapter: %s", name, adapter.State),
	)
}

func providerAdapterToolError(id toolspkg.ToolID, err error) error {
	switch {
	case errors.Is(err, core.ErrProviderAdapterConflict), errors.Is(err, core.ErrProviderAdapterNotManaged):
		return toolspkg.NewToolError(
			toolspkg.ErrorCodeConflict, id, err.Error(), fmt.Errorf("%w: %w", toolspkg.ErrToolConflict, err),
		)
	case errors.Is(err, core.ErrProviderAdapterRegistry):
		return toolspkg.NewToolError(
			toolspkg.ErrorCodeUnavailable, id, "the npm registry check failed",
			fmt.Errorf("%w: %w", toolspkg.ErrToolUnavailable, err),
		)
	default:
		return err
	}
}
