package daemon

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/cmdpalette"
	"github.com/compozy/compozy/internal/components"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/transcriptblock"
)

var _ core.ExtensionComponentService = (*daemonExtensionService)(nil)

func (s *daemonExtensionService) ListExtensionComponents(
	ctx context.Context, actor actorpkg.Context, filter string,
) (contract.ExtensionComponentsResponse, error) {
	response := contract.ExtensionComponentsResponse{Components: make([]contract.ExtensionComponentListItem, 0)}
	catalog, _, err := s.extensionComponentCatalog(ctx, actor)
	if err != nil {
		return response, err
	}
	for _, entry := range catalog {
		if filter == "" || entry.Extension == filter {
			response.Components = append(response.Components, entry.ExtensionComponentListItem)
		}
	}
	return response, nil
}

func (s *daemonExtensionService) RenderExtensionComponent(
	ctx context.Context, actor actorpkg.Context, req contract.RenderExtensionComponentRequest,
) (contract.RenderExtensionComponentResponse, error) {
	var response contract.RenderExtensionComponentResponse
	catalog, scope, err := s.extensionComponentCatalog(ctx, actor)
	if err != nil {
		return response, err
	}
	for _, entry := range catalog {
		if entry.ID != req.Component {
			continue
		}
		if entry.Status == contract.ExtensionComponentInactive {
			return response, extensionpkg.ErrComponentExtensionInactive
		}
		renderer, ok := s.runtime.(components.Renderer)
		if !ok {
			return response, extensionpkg.ErrComponentExtensionUnavailable
		}
		snapshot, err := renderer.RenderComponentSnapshot(
			ctx, extensionpkg.ProfileInstanceKey(entry.Extension, scope.profileID, scope.workspaceID),
			extensionpkg.ComponentRenderRequest{
				Component: entry.Definition.ID,
				Props:     req.Props,
				Context: extensionpkg.ComponentContext{
					Workspace: scope.workspaceID,
					Origin:    transcriptblock.OriginPreview,
				},
			},
		)
		if err != nil {
			return response, previewRenderError(err)
		}
		// Previews leave the daemon like saved cards and live frames, so bound secrets must not reach them.
		block, _, err := cmdpalette.RedactTranscriptBlock(snapshot.Block, redact.RegisteredSecretSnapshot())
		if err != nil {
			return response, fmt.Errorf("redact preview block: %w", err)
		}
		raw, err := json.Marshal(block)
		if err != nil {
			return response, fmt.Errorf("encode preview block: %w", err)
		}
		return contract.RenderExtensionComponentResponse{
			Component: entry.ID,
			Block:     block,
			Nodes:     transcriptblock.NodeCount(block.Root),
			Bytes:     len(raw),
		}, nil
	}
	return response, fmt.Errorf("%w: %q", extensionpkg.ErrComponentUnknown, req.Component)
}

func previewRenderError(err error) error {
	if _, ok := errors.AsType[*transcriptblock.ValidationError](err); ok {
		return err
	}
	for _, known := range []error{
		extensionpkg.ErrComponentUnknown,
		extensionpkg.ErrComponentPropsInvalid,
		extensionpkg.ErrComponentExtensionInactive,
		extensionpkg.ErrComponentRenderTimeout,
	} {
		if errors.Is(err, known) {
			return err
		}
	}
	return fmt.Errorf("%w: %w", extensionpkg.ErrComponentExtensionUnavailable, err)
}

type componentCatalogScope struct {
	profileID   string
	workspaceID string
}

func (s *daemonExtensionService) extensionComponentCatalog(
	ctx context.Context, actor actorpkg.Context,
) (components.Catalog, componentCatalogScope, error) {
	if err := s.checkReady(); err != nil {
		return nil, componentCatalogScope{}, err
	}
	if err := actor.Validate(); err != nil {
		return nil, componentCatalogScope{}, err
	}
	if !actor.Authority.Read {
		return nil, componentCatalogScope{}, actorpkg.ErrPermissionDenied
	}
	workspaceID, err := s.scopedDevelopmentWorkspaceID(ctx, actor)
	if err != nil {
		return nil, componentCatalogScope{}, err
	}
	actor.ReadScope.ProfileID = cmp.Or(strings.TrimSpace(actor.ReadScope.ProfileID), store.DefaultProfileID)
	profile, err := s.extensionReadProfile(ctx, actor)
	if err != nil {
		return nil, componentCatalogScope{}, err
	}
	extensions, err := s.componentExtensions(ctx, workspaceID, profile)
	if err != nil {
		return nil, componentCatalogScope{}, err
	}
	catalog, err := components.BuildCatalog(extensions, profile.Name)
	return catalog, componentCatalogScope{profileID: profile.ID, workspaceID: workspaceID}, err
}

func (s *daemonExtensionService) componentExtensions(
	ctx context.Context, workspaceID string, profile extensionpkg.ProfileLens,
) ([]*extensionpkg.Extension, error) {
	if runtime, ok := s.runtime.(extensionDevRuntime); ok {
		infos := runtime.ListForWorkspace(workspaceID)
		extensions := make([]*extensionpkg.Extension, 0, len(infos))
		for i := range infos {
			key := extensionpkg.InstanceKey{Name: infos[i].Name, WorkspaceID: workspaceID}
			ext, err := s.projectExtensionReadProfile(ctx, runtime, key, profile)
			if errors.Is(err, extensionpkg.ErrExtensionNotFound) {
				continue
			}
			if err != nil {
				return nil, err
			}
			extensions = append(extensions, ext)
		}
		return extensions, nil
	}
	if workspaceID != "" {
		return nil, extensionpkg.ErrExtensionWorkspaceDenied
	}
	infos, err := s.registry.List()
	if err != nil {
		return nil, err
	}
	extensions := make([]*extensionpkg.Extension, 0, len(infos))
	for i := range infos {
		ext, err := s.lookup(infos[i].Name)
		if errors.Is(err, extensionpkg.ErrExtensionNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		extensions = append(extensions, ext)
	}
	return extensions, nil
}

func (s *daemonExtensionService) addNativeExtensionComponents(
	ctx context.Context, actor actorpkg.Context, items []contract.ExtensionPayload,
) error {
	if len(items) == 0 {
		return nil
	}
	response, err := s.ListExtensionComponents(ctx, actor, "")
	if err != nil {
		return err
	}
	byExtension := make(map[string][]contract.ExtensionComponent)
	for _, entry := range response.Components {
		byExtension[entry.Extension] = append(byExtension[entry.Extension], entry.ExtensionComponent)
	}
	for i := range items {
		items[i].TranscriptComponents = byExtension[items[i].Name]
	}
	return nil
}
