package daemon

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/session"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func (n *daemonNativeTools) sessionContinueInterrupted(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input struct {
		SessionID      string `json:"session_id"`
		InterruptionID string `json:"interruption_id"`
	}
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	target, info, err := n.nativeOrchestrationTarget(ctx, scope, req.ToolID, input.SessionID, true)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	if err := authorizeNativeSubagentChildMutation(scope, req.ToolID, info); err != nil {
		return toolspkg.ToolResult{}, err
	}
	manager, ok := n.deps.Sessions.(core.InterruptionManager)
	if !ok {
		return toolspkg.ToolResult{}, errors.New("Session continuation is unavailable.")
	}
	_, err = manager.ClaimInterruption(session.WithToolActor(ctx, scope), session.InterruptionClaim{
		SessionID: target, InterruptionID: input.InterruptionID, Actor: "agent",
	})
	if refused, ok := errors.AsType[*session.InterruptionError](err); ok {
		var reasons []toolspkg.ReasonCode
		if refused.Reason != "" {
			reasons = append(reasons, toolspkg.ReasonCode(refused.Reason))
		}
		return toolspkg.ToolResult{}, toolspkg.NewToolError(
			toolspkg.ErrorCode(refused.Code),
			req.ToolID,
			refused.Error(),
			err,
			reasons...)
	}
	if err != nil {
		return toolspkg.ToolResult{}, nativeSessionOrchestrationError(req.ToolID, err)
	}
	return structuredResult(contract.ContinueInterruptedResponse{SessionID: target, Status: "continuing"}, "continuing")
}
