package daemon

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/compozy/compozy/internal/outboundpolicy"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

// approveInspection checks the bound input before the bridge creates a permission request.
func (b *toolApprovalBridge) approveInspection(
	ctx context.Context, scope toolspkg.Scope, call *toolspkg.CallRequest, view *toolspkg.ToolView,
) (bool, error) {
	if inspectionUnavailable(scope, call, view) {
		return false, nil
	}
	if view.Decision.SystemPermissionMode == "" && b.registry != nil && call.ToolID == toolspkg.ToolIDTerminalExec {
		var direct struct {
			Risk string `json:"risk"`
		}
		if json.Unmarshal(call.Input, &direct) != nil || direct.Risk != terminalpkg.ApprovalInspection {
			return false, nil
		}
		current, err := b.registry.Get(ctx, scope, call.ToolID)
		if err != nil {
			return false, nil
		}
		view = &current
	}
	if !view.AllowsInspection(ctx) || !b.inspectionInput(ctx, scope, call) {
		return false, nil
	}
	if b.grants != nil {
		operation := *call
		operation.Input = toolspkg.ApprovalOperationInput(view.Descriptor, call.Input)
		key, err := toolApprovalGrantKey(scope, operation, call.ToolID)
		if err != nil {
			return false, nil
		}
		grant, found, err := b.grants.LookupApprovalGrant(ctx, key)
		if err != nil {
			return false, nil
		}
		if found && grant.Decision == toolspkg.ApprovalGrantReject {
			return true, toolApprovalRejectedError(call.ToolID)
		}
	}
	setToolApprovalLabel(call, terminalpkg.ApprovalInspection)
	b.logToolApprovalApplied(ctx, scope, *call, terminalpkg.ApprovalInspection)
	return true, nil
}

func inspectionUnavailable(
	scope toolspkg.Scope, call *toolspkg.CallRequest, view *toolspkg.ToolView,
) bool {
	return view == nil || view.Descriptor.Source.Kind != toolspkg.SourceBuiltin ||
		scope.RemoteCaller != nil || scope.Operator || scope.ProfileSwitchAuthorized ||
		call.ForwardComputer != "" || call.ApprovalToken != "" || call.ToolID != view.Descriptor.ID
}

func (b *toolApprovalBridge) inspectionInput(
	ctx context.Context,
	scope toolspkg.Scope,
	call *toolspkg.CallRequest,
) bool {
	switch call.ToolID {
	case toolspkg.ToolIDTerminalExec:
		var input terminalExecInput
		if b.inspectExec == nil || json.Unmarshal(call.Input, &input) != nil ||
			input.Workspace != "" && input.Workspace != scope.WorkspaceID ||
			call.WorkspaceID != "" && call.WorkspaceID != scope.WorkspaceID ||
			len(input.Env) != 0 || len(input.Credentials) != 0 {
			return false
		}
		request := terminalInspectionRequest(scope, call, input)
		return b.inspectExec(ctx, request)
	case toolspkg.ToolIDBrowserOpen, toolspkg.ToolIDBrowserNavigate:
		var input struct {
			URL       string          `json:"url"`
			Direction string          `json:"direction"`
			Reload    bool            `json:"reload"`
			Body      json.RawMessage `json:"body"`
		}
		return json.Unmarshal(call.Input, &input) == nil && !input.Reload && strings.TrimSpace(input.Direction) == "" &&
			len(input.Body) == 0 && outboundpolicy.PublicWebRead(ctx, input.URL)
	default:
		return false
	}
}

func terminalInspectionRequest(
	scope toolspkg.Scope,
	call *toolspkg.CallRequest,
	input terminalExecInput,
) terminalpkg.ExecRequest {
	return terminalpkg.ExecRequest{
		WS: scope.WorkspaceID, Worktree: input.Worktree, Command: input.Command, Args: input.Args, Cwd: input.Cwd,
		Actor: terminalpkg.Actor{
			Kind: terminalpkg.ActorKindAgent, ID: call.AgentName, ProfileID: scope.ProfileID,
			SessionID: call.SessionID, RunID: call.RunID, Generation: call.Generation,
		},
	}
}
