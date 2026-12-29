package daemon

import (
	"context"
	"database/sql"
	"errors"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/operations"
	"github.com/compozy/compozy/internal/tools"
)

func (n *daemonNativeTools) operationCall(
	ctx context.Context,
	scope tools.Scope,
	req tools.CallRequest,
) (result tools.ToolResult, callErr error) {
	api := n.deps.AgentInstances()
	if api == nil || api.Operations == nil {
		return result, nativeUnavailableError(req.ToolID, "Operations are unavailable.")
	}
	var input struct {
		followUpTarget
		State       string `json:"state"`
		OperationID string `json:"operation_id"`
		Sent        *bool  `json:"sent"`
	}
	if err := decodeNativeInput(req, &input); err != nil {
		return result, err
	}
	if scope.AgentShell {
		if scope.ShellSessionID == "" {
			return result, agentinstance.ErrForbidden
		}
		scope.SessionID, scope.Operator = scope.ShellSessionID, false
	}
	actor, err := n.nativeInstanceActor(ctx, scope)
	if err != nil {
		return result, err
	}
	defer func() { callErr = nativeInstanceError(req.ToolID, callErr, api.MaxActiveInstances) }()
	action := nativeInstanceActionReports
	if req.ToolID == tools.ToolIDOperationResolve {
		if scope.AllProfiles || scope.RemoteCaller != nil {
			return result, agentinstance.ErrForbidden
		}
		if input.Sent == nil || input.OperationID == "" {
			return result, nativeCommandInvalidInputError(req.ToolID, "Specify operation_id and sent.")
		}
		action = "operation_resolve"
	}
	target := nativeInstanceInput{ID: input.InstanceID, Agent: input.Agent, Workspace: input.Workspace}
	if err := target.applyScope(scope, req.ToolID); err != nil {
		return result, err
	}
	if target.ID == "" && target.Agent == "" {
		return result, nativeCommandInvalidInputError(req.ToolID, "Specify an agent or instance ID.")
	}
	query, err := n.nativeInstanceQuery(ctx, scope, &target, actor, action)
	if err != nil {
		return result, err
	}
	instance, err := nativeInstanceTarget(ctx, api, actor, target.ID, query)
	if err != nil {
		return result, err
	}
	if err := n.authorizeNativeInstanceAction(ctx, api, scope, actor, instance, target, action); err != nil {
		return result, err
	}
	if action == nativeInstanceActionReports {
		out, err := api.ListOperations(ctx, instance.ID, input.State)
		if errors.Is(err, core.ErrOperationState) {
			return result, nativeInputError(req.ToolID, err)
		}
		if err != nil {
			return result, err
		}
		return structuredResult(out, "External actions")
	}
	out, err := api.ResolveOperation(ctx, input.OperationID, operations.Proof{
		InstanceID: instance.ID, SessionID: scope.SessionID, Person: scope.HumanOperator(), Sent: *input.Sent,
	})
	switch {
	case errors.Is(err, operations.ErrProofRequired):
		denied := tools.NewToolError(
			tools.ErrorCodeOperationProofRequired,
			req.ToolID,
			"Read the matching result from the same account or ask the operator.",
			err,
		)
		denied.HTTPStatus, denied.PublicMessage = 400, denied.Message
		return result, denied
	case errors.Is(err, sql.ErrNoRows):
		return result, agentinstance.ErrNotFound
	case errors.Is(err, operations.ErrNotUncertain):
		return result, agentinstance.ErrConflict
	case err != nil:
		return result, err
	}
	return structuredResult(out, "Resolved action")
}
