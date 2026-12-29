package daemon

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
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
	if !view.AllowsInspection(ctx) {
		return false, nil
	}
	label := terminalpkg.ApprovalInspection
	if localBrowserOpen(call) {
		label = toolApprovalApprovedOnceLabel
	} else if !b.inspectionInput(ctx, scope, call) {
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
	setToolApprovalLabel(call, label)
	b.logToolApprovalApplied(ctx, scope, *call, label)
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
		target := browserReadTarget(call.Input)
		return target != "" && outboundpolicy.PublicWebRead(ctx, target)
	default:
		return false
	}
}

func browserReadTarget(raw json.RawMessage) string {
	var input struct {
		URL       string `json:"url"`
		Direction string `json:"direction"`
		Reload    bool   `json:"reload"`
		Method    string `json:"method"`
		Body      string `json:"body"`
		Data      string `json:"data"`
	}
	if json.Unmarshal(raw, &input) != nil || input.Reload || strings.TrimSpace(input.Direction) != "" ||
		input.Body != "" || input.Data != "" {
		return ""
	}
	switch strings.ToUpper(input.Method) {
	case "", http.MethodGet, http.MethodHead:
		return input.URL
	default:
		return ""
	}
}

// Opening a local development tab is coordination. It does not grant navigation
// to private networks or make the target a public inspection.
func localBrowserOpen(call *toolspkg.CallRequest) bool {
	if call.ToolID != toolspkg.ToolIDBrowserOpen {
		return false
	}
	raw := browserReadTarget(call.Input)
	target, err := url.Parse(raw)
	if err != nil || strings.Contains(raw, "\\") || !outboundpolicy.IsExplicitLoopbackHost(target.Hostname()) {
		return false
	}
	target.Fragment = ""
	return outboundpolicy.New(true).ValidateURL(target) == nil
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
