package daemon

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/agentoutput"
	"github.com/compozy/compozy/internal/listcursor"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

const daemonGlobalLabel = "Global"

func (n *daemonNativeTools) nativeAgentActivity(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
	input nativeInstanceInput,
	actor workspaceaccess.ActorRef,
) (toolspkg.ToolResult, error) {
	if input.Days == 0 {
		input.Days = 30
	}
	if input.Days < 1 || input.Days > 365 {
		return toolspkg.ToolResult{}, errors.New("days must be from 1 to 365")
	}
	if input.AllWorkspaces {
		return toolspkg.ToolResult{}, errors.New("choose one workspace for agent activity")
	}
	if scope.AllProfiles {
		return toolspkg.ToolResult{}, nativeInputError(req.ToolID, errors.New("agent activity belongs to one profile"))
	}
	target, err := n.nativeResolvedWorkspace(ctx, req.ToolID, input.Workspace, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	workspaceID, err := nativeResolvedRegistryWorkspaceID(&target)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	if !scope.Operator {
		if n.deps.WorkspaceAccess == nil {
			return toolspkg.ToolResult{}, agentinstance.ErrForbidden
		}
		decision, err := workspaceaccess.AuthorizeForCall(ctx, n.deps.WorkspaceAccess,
			&workspaceaccess.Request{
				Actor:    actor,
				Target:   workspaceaccess.ScopeTarget(workspaceID, scope.ProfileID),
				ReadOnly: true,
				Seam:     workspaceaccess.SeamTool,
			},
		)
		if err != nil {
			return toolspkg.ToolResult{}, err
		}
		if !decision.Allowed {
			return toolspkg.ToolResult{}, agentinstance.ErrForbidden
		}
		markNativeCrossing(ctx, decision)
	}
	if req.ToolID == toolspkg.ToolIDAgentDeliveries {
		return n.nativeAgentDeliveries(ctx, scope.ProfileID, workspaceID, &input)
	}
	reader, ok := n.deps.AgentInstances().Store.(agentinstance.ActivityReader)
	if !ok {
		return toolspkg.ToolResult{}, errors.New("agent activity unavailable")
	}
	result, err := reader.ReadActivity(
		ctx,
		agentinstance.ActivityQuery{
			ProfileID:    scope.ProfileID,
			WorkspaceIDs: []string{workspaceID},
			AgentName:    input.Agent,
			Since:        store.LocalDayStart(time.Now(), input.Days-1),
		},
	)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	label := target.Name
	if workspaceID == "" {
		label = daemonGlobalLabel
	}
	for index := range result.CostByProject {
		result.CostByProject[index].Scope = label
	}
	return structuredResult(result, "Agent activity")
}

func (n *daemonNativeTools) nativeAgentDeliveries(
	ctx context.Context,
	profileID, workspaceID string,
	input *nativeInstanceInput,
) (toolspkg.ToolResult, error) {
	reader, ok := n.deps.AgentInstances().Store.(agentoutput.Reader)
	if !ok {
		return toolspkg.ToolResult{}, errors.New("agent deliveries unavailable")
	}
	page, err := reader.ListAgentDeliveries(
		ctx,
		agentoutput.Query{
			ProfileID:    profileID,
			WorkspaceIDs: []string{workspaceID},
			Agent:        input.Agent,
			Kind:         input.Kind,
			Proof:        input.Proof,
			Since:        input.Since,
			Until:        input.Until,
			Cursor:       input.Cursor,
			Limit:        input.Limit,
		},
	)
	if errors.Is(err, listcursor.ErrInvalid) || errors.Is(err, agentoutput.ErrFilter) {
		return toolspkg.ToolResult{}, nativeInputError(toolspkg.ToolIDAgentDeliveries, err)
	}
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	return structuredResult(page, "Agent deliveries")
}
