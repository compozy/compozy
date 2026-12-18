package daemon

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/core"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func (n *daemonNativeTools) nativeProposal(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
	verb string,
) (toolspkg.ToolResult, error) {
	var empty toolspkg.ToolResult
	if err := toolspkg.ProposalOperatorGuard(scope, req.ToolID); err != nil {
		return empty, err
	}
	var input struct {
		ID       string `json:"id"`
		ReportID string `json:"report_id"`
		Proposal *int   `json:"proposal"`
		Until    string `json:"until"`
	}
	if err := decodeNativeInput(req, &input); err != nil {
		return empty, err
	}
	api := n.deps.AgentInstances()
	if api == nil {
		return empty, errors.New("agent instances unavailable")
	}
	instance, err := api.Store.Get(ctx, input.ID)
	if err == nil &&
		(scope.AllProfiles || instance.ProfileID != scope.ProfileID || instance.WorkspaceID != scope.WorkspaceID) {
		err = agentinstance.ErrNotFound
	}
	if err == nil {
		actor := workspaceaccess.ActorRef{Kind: workspaceaccess.ActorHuman, Operator: true}
		err = api.Authority.Authorize(ctx, actor, instance, "reports")
	}
	var response any
	if err == nil {
		response, err = api.ChangeProposal(ctx, instance, verb, input.ReportID, input.Proposal, input.Until)
	}
	if err != nil {
		if status, code := core.ProposalError(err); status != 0 {
			failure := toolspkg.NewToolError(toolspkg.ErrorCode(code), req.ToolID, code, err)
			failure.HTTPStatus = status
			failure.PublicMessage = code
			return empty, failure
		}
		return empty, err
	}
	return structuredResult(response, "Instance proposal "+verb)
}
