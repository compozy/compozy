package extensionpkg

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"strings"

	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/extension/contract"
	"github.com/compozy/compozy/internal/extensionassets"
)

type hostAPIAssetStorage struct {
	home     config.HomePaths
	registry *Registry
}

func WithHostAPIAssets(home config.HomePaths, registry *Registry) HostAPIOption {
	return func(handler *HostAPIHandler) {
		handler.assets = hostAPIAssetStorage{home: home, registry: registry}
	}
}

func (h *HostAPIHandler) handleAssetsRegister(ctx context.Context, raw json.RawMessage) (any, error) {
	var params contract.AssetsRegisterParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	scope, err := h.assetScope(ctx, strings.TrimSpace(params.WorkspaceID))
	if err != nil {
		return nil, err
	}
	asset, thumb, err := scope.Register(params.Path, params.ThumbPath)
	switch {
	case err == nil:
		return contract.AssetsRegisterResult{Asset: asset, ThumbAsset: thumb}, nil
	case errors.Is(err, fs.ErrNotExist):
		return nil, invalidParamsRPCError(extensionassets.ErrNotFound)
	case errors.Is(err, extensionassets.ErrOutsideScope),
		errors.Is(err, extensionassets.ErrType), errors.Is(err, extensionassets.ErrTooLarge):
		return nil, invalidParamsRPCError(err)
	default:
		return nil, unavailableRPCError(errors.New("could not store extension asset"))
	}
}

func (h *HostAPIHandler) assetScope(ctx context.Context, workspaceID string) (extensionassets.Scope, error) {
	key, ok := hostAPIInstanceKeyFromContext(ctx)
	if !ok || key.Name == "" || workspaceID == "" || (!key.IsGlobal() && key.WorkspaceID != workspaceID) {
		return extensionassets.Scope{}, invalidParamsRPCError(
			errors.New("asset workspace must match the extension scope"),
		)
	}
	if h.workspaces == nil || h.assets.registry == nil {
		return extensionassets.Scope{}, unavailableRPCError(errors.New("extension asset service is unavailable"))
	}
	profileID := hostAPIProfileID(ctx)
	workspace, err := h.workspaces.Resolve(ctx, workspaceID)
	if err != nil || workspace.ID != workspaceID {
		return extensionassets.Scope{}, invalidParamsRPCError(
			errors.New("asset workspace must be a registered workspace"),
		)
	}
	if !h.assets.allowsScope(ctx, key, workspaceID, profileID) {
		return extensionassets.Scope{}, invalidParamsRPCError(errors.New("extension is not enabled in the asset scope"))
	}
	return extensionassets.Scope{
		Home:      h.assets.home,
		Extension: key.Name,
		Workspace: workspaceID,
		Profile:   profileID,
	}, nil
}

func (s *hostAPIAssetStorage) allowsScope(ctx context.Context, key InstanceKey, workspaceID, profileID string) bool {
	enabled, err := s.registry.IsEnabledForProfileContext(ctx, key.Name, profileID)
	if err != nil || !enabled {
		return false
	}
	if _, err := s.registry.GetDevLink(key.Name, workspaceID); err == nil {
		return key.WorkspaceID == workspaceID
	} else if !errors.Is(err, ErrExtensionNotDevLinked) {
		return false
	}
	installation, err := s.registry.ResolveInstallation(ctx, key.Name, InstallationScope{
		WorkspaceID: workspaceID, ProfileID: profileID,
	})
	if err != nil {
		return false
	}
	owner := InstanceKey{
		Name:        key.Name,
		ProfileID:   installation.Scope.ProfileID,
		WorkspaceID: installation.Scope.WorkspaceID,
	}
	return runtimeKeyForInstallation(ProfileInstanceKey(key.Name, profileID, workspaceID), owner) == key
}
