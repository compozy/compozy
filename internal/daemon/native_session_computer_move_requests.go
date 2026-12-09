package daemon

import (
	"context"
	"net/http"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/remotehost"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func (n *daemonNativeTools) proposeComputerMove(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	_, remote := remotehost.PrincipalFromContext(ctx)
	_, app := core.AppTokenFromContext(ctx)
	if remote || app || scope.Operator || scope.SessionID == "" {
		return toolspkg.ToolResult{}, nativeComputerToolError(req.ToolID, "move_not_eligible",
			"Only the calling agent session can propose a move.", http.StatusForbidden, nil)
	}
	coordinator, err := n.moveToolCoordinator(ctx, scope, req, false)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	var input struct {
		Computer           string `json:"computer"`
		ContinuationPrompt string `json:"continuation_prompt"`
		Reason             string `json:"reason"`
	}
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	id, computer, err := coordinator.Propose(
		ctx,
		scope.SessionID,
		input.Computer,
		input.ContinuationPrompt,
		input.Reason,
	)
	if err != nil {
		return toolspkg.ToolResult{}, nativeComputerMoveError(req.ToolID, err)
	}
	const instruction = "End your turn now. The user confirms or dismisses the move in the session."
	return structuredResult(struct {
		Status      string                                       `json:"status"`
		RequestID   string                                       `json:"request_id"`
		Computer    *contract.ComputerMoveRequestComputerPayload `json:"computer,omitempty"`
		Instruction string                                       `json:"instruction"`
	}{
		Status: "pending", RequestID: id, Computer: computer, Instruction: instruction,
	}, instruction)
}

func (n *daemonNativeTools) confirmComputerMove(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	coordinator, err := n.moveToolCoordinator(ctx, scope, req, true)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	var input struct {
		MoveID string `json:"move_id"`
		contract.ConfirmComputerMoveRequest
	}
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	result, err := coordinator.Confirm(ctx, input.MoveID, input.ConfirmComputerMoveRequest)
	if err != nil {
		return toolspkg.ToolResult{}, nativeComputerMoveError(req.ToolID, err)
	}
	return structuredResult(result, "Confirmed move writers")
}
