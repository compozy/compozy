package daemon

import (
	"context"
	"net/http"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/instancemove"
	"github.com/compozy/compozy/internal/tools"
)

func (n *daemonNativeTools) nativeAgentMove(ctx context.Context, scope tools.Scope,
	req tools.CallRequest) (tools.ToolResult, error) {
	var input struct {
		contract.AgentInstanceMoveRequest
		ID     string `json:"id"`
		MoveID string `json:"move_id"`
	}
	if err := decodeNativeInput(req, &input); err != nil {
		return tools.ToolResult{}, err
	}
	api := n.deps.AgentInstances()
	if api == nil || api.Moves == nil {
		return tools.ToolResult{}, nativeComputerToolError(req.ToolID, instancemove.Unavailable,
			"Agent moves are unavailable.", http.StatusServiceUnavailable, nil)
	}
	actor, err := n.nativeInstanceActor(ctx, scope)
	if err != nil {
		return tools.ToolResult{}, err
	}
	var j *instancemove.Journal
	if req.ToolID == tools.ToolIDAgentInstanceMoveStatus {
		j, err = api.Moves.Store.ReadMove(ctx, input.MoveID)
		if err != nil {
			return tools.ToolResult{}, nativeInstanceError(
				req.ToolID,
				agentinstance.ErrNotFound,
				api.MaxActiveInstances,
			)
		}
		input.ID = j.InstanceID
	}
	instance, err := api.Store.Get(ctx, input.ID)
	if err == nil && j != nil &&
		(j.Local().ProfileID != instance.ProfileID || j.Local().WorkspaceID != instance.WorkspaceID) {
		err = agentinstance.ErrNotFound
	}
	if err == nil {
		err = n.authorizeNativeInstanceAction(
			ctx,
			api,
			scope,
			actor,
			instance,
			nativeInstanceInput{ID: input.ID},
			nativeInstanceActionGet,
		)
	}
	if err != nil {
		return tools.ToolResult{}, nativeInstanceError(req.ToolID, err, api.MaxActiveInstances)
	}
	if j != nil {
		return structuredResult(api.MoveView(ctx, j), "Agent move status")
	}
	result, err := api.MovePlan(ctx, instance, input.AgentInstanceMoveRequest, false)
	if err != nil {
		return tools.ToolResult{}, nativeComputerToolError(req.ToolID, tools.ErrorCode(instancemove.Code(err)),
			"The agent move plan is unavailable.", http.StatusConflict, nil)
	}
	return structuredResult(result, "Agent move proposal")
}
