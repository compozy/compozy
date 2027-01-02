package daemon

import (
	"context"
	"errors"
	"slices"

	"github.com/compozy/compozy/internal/session"

	skillspkg "github.com/compozy/compozy/internal/skills"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func newSkillActivationContextProvider(state *bootState) skillspkg.ActivationContextProvider {
	return func(ctx context.Context, target skillspkg.ActivationTarget) (skillspkg.ActivationContext, error) {
		var result skillspkg.ActivationContext
		if state == nil {
			return result, nil
		}
		if manager, ok := state.sessions.(*session.Manager); ok && target.SessionID != "" {
			limit, err := delegatedSkillLimit(ctx, target.SessionID, manager.StoredStatusWithoutInstance)
			if err != nil {
				return result, err
			}
			result.SkillLimit = limit
		}
		if !target.NeedsTools || state.toolRegistry == nil {
			return result, nil
		}

		views, err := state.toolRegistry.List(ctx, toolspkg.Scope{
			ProfileID:   target.ProfileID,
			WorkspaceID: target.WorkspaceID,
			SessionID:   target.SessionID,
			AgentName:   target.AgentName,
		})
		if err != nil {
			return skillspkg.ActivationContext{}, err
		}
		toolIDs := make([]string, 0, len(views))
		for idx := range views {
			toolIDs = append(toolIDs, string(views[idx].Descriptor.ID))
		}
		result.Tools = toolIDs
		return result, nil
	}
}

// A remote root bounds the entire local spawn chain, including an empty grant.
func delegatedSkillLimit(
	ctx context.Context,
	id string,
	lookup func(context.Context, string) (*session.Info, error),
) (*[]string, error) {
	info, err := lookup(ctx, id)
	if errors.Is(err, session.ErrSessionNotFound) {
		return nil, nil
	}
	if err != nil || info == nil || info.Lineage == nil {
		return nil, err
	}
	root := info
	if rootID := info.Lineage.RootSessionID; rootID != "" && rootID != id {
		root, err = lookup(ctx, rootID)
		if err != nil {
			return nil, err
		}
	}
	if root == nil || !root.Lineage.RemoteSubagentRoot(root.ID) {
		return nil, nil
	}
	ceiling := root.Lineage.PermissionPolicy.Thaw().Skills
	names := slices.DeleteFunc(
		info.Lineage.PermissionPolicy.Thaw().Skills,
		func(name string) bool { return !slices.Contains(ceiling, name) },
	)
	return &names, nil
}
