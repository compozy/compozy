package daemon

import (
	"context"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/cmdpalette"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	extensionprotocol "github.com/compozy/compozy/internal/extensionprotocol"
	"github.com/compozy/compozy/internal/sessionpanel"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

type sessionPanelRuntime interface {
	SessionPanels(string, extensionpkg.ProfileLens) ([]extensionpkg.SessionPanelContribution, error)
}

func (d *Daemon) configureSessionPanels(state *bootState, views *cmdpalette.Service) {
	if state.sessions == nil || state.toolRegistry == nil {
		return
	}
	var pending func(context.Context, string, []string) ([]store.PendingInteraction, error)
	if reader, ok := state.sessions.(core.SessionAttentionManager); ok {
		pending = reader.PendingInteractions
	}
	state.deps.SessionPanels = sessionpanel.New(
		state.sessions.Status,
		func(workspace string, lens cmdpalette.ProfileLens) ([]sessionpanel.Contribution, error) {
			runtime, ok := state.currentExtensionRuntime().(sessionPanelRuntime)
			if !ok {
				return nil, nil
			}
			items, err := runtime.SessionPanels(
				workspace,
				extensionpkg.ProfileLens{ID: string(lens.ID), Name: lens.Name},
			)
			if err != nil {
				return nil, err
			}
			result := make([]sessionpanel.Contribution, 0, len(items))
			for i := range items {
				item := &items[i]
				result = append(result, sessionpanel.Contribution{
					Manifest: item.Panel, Extension: item.Extension, Healthy: item.Healthy, Tools: item.Tools,
					OperatorOnly: item.OperatorOnly,
				})
			}
			return result, nil
		},
		views.OpenSession, state.toolRegistry, d.now, pending,
	)
}

func sessionPanelBadgeWriter(state *bootState) extensionpkg.PanelBadgeWriter {
	if state.deps.SessionPanels == nil || state.profiles == nil {
		return nil
	}
	return func(ctx context.Context, extension, profileID string, params extensionprotocol.PanelBadgeParams) error {
		name, err := state.profiles.ProfileName(ctx, profileID)
		if err != nil {
			return err
		}
		workspaceID := params.WorkspaceID
		if workspaceID == workspaceaccess.UserSelector {
			workspaceID = ""
		}
		return state.deps.SessionPanels.Badge(ctx, sessionpanel.Scope{
			Profile:   cmdpalette.ScopedProfileLens(cmdpalette.ProfileLensID(profileID), name),
			Workspace: workspaceID, Session: params.SessionID,
		}, extension, params)
	}
}
