package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"slices"

	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func nativeAggregateTool(id toolspkg.ToolID, input json.RawMessage) bool {
	switch id {
	case toolspkg.ToolIDWorkspaceFolderList, toolspkg.ToolIDWorkspaceFolderCreate, toolspkg.ToolIDWorkspaceFolderRename,
		toolspkg.ToolIDWorkspaceFolderDelete, toolspkg.ToolIDWorkspaceFolderReorder, toolspkg.ToolIDWorkspaceMove,
		toolspkg.ToolIDWorkspaceReorder, toolspkg.ToolIDSessionLabelManage:
		return true
	case toolspkg.ToolIDAgentInstanceList:
		var selection struct {
			AllWorkspaces bool `json:"all_workspaces"`
			Peers         bool `json:"peers"`
		}
		return json.Unmarshal(input, &selection) == nil && selection.AllWorkspaces && !selection.Peers
	case toolspkg.ToolIDSessionArchiveStopped, toolspkg.ToolIDSessionCleanup, toolspkg.ToolIDSessionMarkSeenBatch:
		var selection struct {
			AllWorkspaces bool `json:"all_workspaces"`
		}
		return json.Unmarshal(input, &selection) == nil && selection.AllWorkspaces
	default:
		return false
	}
}

func aggregateTarget(id toolspkg.ToolID, profile string, all bool) workspaceaccess.TargetRef {
	if all {
		profile = ""
	}
	return workspaceaccess.TargetRef{
		Kind:        workspaceaccess.TargetAggregate,
		Surface:     id.String(),
		ProfileID:   profile,
		AllProfiles: all,
	}
}

func (b *nativeWorkspaceInputBinder) authorizeAggregate(
	ctx context.Context,
	scope toolspkg.Scope,
	d toolspkg.Descriptor,
	call toolspkg.CallRequest,
) error {
	if scope.SessionID != "" && !slices.Contains(d.Toolsets, toolspkg.ToolsetIDExtensions) {
		if handled, err := b.authorizeProfileInput(ctx, scope, d, call, ""); handled || err != nil {
			return err
		}
	}
	actor, profile, err := b.nativeWorkspaceAccessActor(ctx, scope)
	if err != nil {
		return errors.Join(nativeWorkspaceAccessDeniedError(d.ID), err)
	}
	scope.ProfileID = profile
	target := aggregateTarget(d.ID, profile, scope.AllProfiles)
	label := nativeAccessPromptProfilePrefix + profile
	if target.AllProfiles {
		label = nativeAccessAllProjectsLabel
	}
	_, err = b.authorizeAccessTarget(ctx, scope, d, call, actor, nativeAccessTarget{ref: target, label: label})
	return err
}

// A direct handler call has no dispatch record and must pass the same policy.
func (n *daemonNativeTools) aggregateDecision(
	ctx context.Context,
	id toolspkg.ToolID,
	scope toolspkg.Scope,
) (workspaceaccess.Decision, error) {
	if scope.Operator {
		return workspaceaccess.Decision{Allowed: true, Source: workspaceaccess.SourceOperator}, nil
	}
	if scope.SessionID == "" || n.deps.Sessions == nil {
		return workspaceaccess.Decision{}, nativeWorkspaceAccessDeniedError(id)
	}
	profile := scope.ProfileID
	if profile == "" {
		info, err := storedSessionStatus(ctx, n.deps.Sessions, scope.SessionID)
		if err != nil {
			return workspaceaccess.Decision{}, err
		}
		if info == nil {
			return workspaceaccess.Decision{}, nativeWorkspaceAccessDeniedError(id)
		}
		profile = info.ProfileID
	}
	target := aggregateTarget(id, profile, scope.AllProfiles)
	return workspaceaccess.AuthorizeForCall(ctx, n.deps.WorkspaceAccess, &workspaceaccess.Request{
		Actor: workspaceaccess.ActorRef{
			Kind:        workspaceaccess.ActorAgentSession,
			SessionID:   scope.SessionID,
			WorkspaceID: scope.WorkspaceID,
			AgentName:   scope.AgentName,
		},
		Target:   target,
		Seam:     workspaceaccess.SeamTool,
		ReadOnly: id == toolspkg.ToolIDWorkspaceFolderList || id == toolspkg.ToolIDSessionMessages,
	})
}

func (n *daemonNativeTools) requireAggregateAccess(
	ctx context.Context,
	id toolspkg.ToolID,
	scope toolspkg.Scope,
) error {
	decision, err := n.aggregateDecision(ctx, id, scope)
	if err != nil {
		return err
	}
	if !decision.Allowed {
		return nativeWorkspaceAccessDecisionError(id, decision)
	}
	markNativeCrossing(ctx, decision)
	return nil
}
