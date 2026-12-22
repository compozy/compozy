package extensionpkg

import (
	"context"
	"errors"
	"strings"

	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

func (h *HostAPIHandler) resolveWorkspaceRegistrationID(ctx context.Context, rawWorkspace string) (string, error) {
	trimmed := strings.TrimSpace(rawWorkspace)
	if trimmed == "" {
		return "", nil
	}
	if h.workspaces == nil {
		return trimmed, nil
	}
	resolved, err := h.workspaces.Resolve(ctx, trimmed)
	if err != nil {
		return "", err
	}
	return hostAPIResolvedWorkspaceRegistrationID(&resolved)
}

// hostAPIRegistrationResolver checks the root and identity of a workspace without its config, agents, and skills.
type hostAPIRegistrationResolver interface {
	ResolveRegistration(ctx context.Context, ref string) (workspacepkg.Workspace, error)
}

var _ hostAPIRegistrationResolver = (*workspacepkg.Resolver)(nil)

// rateScopeWorkspaceID names the rate bucket of a request. It runs before every limited method, so it reads only
// the registration. The method itself still reports a workspace whose config or resources do not load.
func (h *HostAPIHandler) rateScopeWorkspaceID(ctx context.Context, rawWorkspace string) (string, error) {
	registrations, ok := h.workspaces.(hostAPIRegistrationResolver)
	trimmed := strings.TrimSpace(rawWorkspace)
	if !ok || trimmed == "" {
		return h.resolveWorkspaceRegistrationID(ctx, trimmed)
	}
	registered, err := registrations.ResolveRegistration(ctx, trimmed)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(registered.ID), nil
}

func (h *HostAPIHandler) resolveRequiredWorkspaceID(ctx context.Context, rawWorkspace string) (string, error) {
	workspaceID, err := h.resolveWorkspaceRegistrationID(ctx, rawWorkspace)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(workspaceID) == "" {
		return "", invalidParamsRPCError(errors.New("workspace_id is required"))
	}
	return strings.TrimSpace(workspaceID), nil
}

func hostAPIResolvedWorkspaceRegistrationID(resolved *workspacepkg.ResolvedWorkspace) (string, error) {
	if resolved == nil {
		return "", errors.New("extension: resolved workspace is required")
	}
	workspaceID := strings.TrimSpace(resolved.ID)
	if workspaceID == "" {
		return "", errors.New("extension: resolved workspace registration id is empty")
	}
	return workspaceID, nil
}
