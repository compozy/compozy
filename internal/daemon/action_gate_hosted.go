package daemon

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/actiongate"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/terminal"
	"github.com/compozy/compozy/internal/tools"
)

// ChecksBoundActions requires the same decision for calls below the permission ceiling.
func (b *toolApprovalBridge) ChecksBoundActions() bool { return b != nil && b.actions != nil }

func (b *toolApprovalBridge) decideHosted(ctx context.Context, scope tools.Scope, request *tools.CallRequest,
	view *tools.ToolView, prompt toolApprovalPromptPolicy, providerID string) error {
	call := *request
	if view == nil || view.Decision.SystemPermissionMode == "" {
		if b.registry == nil {
			return toolApprovalError(call.ToolID, "Tool policy is unavailable.", tools.ReasonApprovalUnreachable)
		}
		current, err := b.registry.Get(ctx, scope, call.ToolID)
		if err != nil {
			return err
		}
		view = &current
	}
	d := view.Descriptor
	operation := call
	operation.Input = tools.ApprovalOperationInput(d, call.Input)
	level := config.PermissionMode(view.Decision.SystemPermissionMode)
	action := b.boundHostedAction(ctx, scope, call, view, level)
	if !action.facts.Denied && level != config.PermissionModeDenyAll {
		remembered, err := b.rememberedAction(ctx, scope, operation, d)
		if err != nil {
			return err
		}
		if !prompt.force || remembered != actiongate.DecisionAllow {
			action.facts.Remembered = remembered
		}
	}
	if call.ApprovedDispatch() {
		return b.dispatchApprovedAction(ctx, scope, request, d, level, &action)
	}
	result, err := b.actions.decide(ctx, action)
	if err != nil {
		return err
	}
	if b.shouldBindHostedOperation(&result, request) {
		if err := b.operationState.bindHostedOperation(
			ctx,
			scope,
			request,
			d,
			result.class,
			result.record.InstanceID,
		); err != nil {
			return err
		}
	}
	switch actiongate.Verdict(result.record.Verdict) {
	case actiongate.Refuse:
		// Deny all used to reject the approval through ACP. Keep that public error without opening a prompt.
		if level == config.PermissionModeDenyAll || action.facts.Remembered == actiongate.DecisionReject {
			return toolApprovalRejectedError(call.ToolID)
		}
		return tools.NewToolError(
			tools.ErrorCodeDenied,
			call.ToolID,
			result.record.Reason,
			tools.ErrToolDenied,
			tools.ReasonPolicyDenied,
		)
	case actiongate.Run:
		return b.runHosted(ctx, scope, request, view, call, level, &action, &result)
	case actiongate.Ask:
		return b.askHosted(ctx, scope, request, view, prompt, providerID, call, operation, d, &result)
	default:
		return tools.ErrToolDenied
	}
}

func (b *toolApprovalBridge) shouldBindHostedOperation(result *actionResult, request *tools.CallRequest) bool {
	return b.operationState != nil && result.record.Verdict != string(actiongate.Refuse) && request.CanHoldApproval()
}

func (b *toolApprovalBridge) runHosted(
	ctx context.Context, scope tools.Scope, request *tools.CallRequest, view *tools.ToolView,
	call tools.CallRequest, level config.PermissionMode, action *boundAction, result *actionResult,
) error {
	if !view.Decision.ApprovalRequired && call.ToolID != tools.ToolIDTerminalExec {
		return nil
	}
	label := toolApprovalApprovedOnceLabel
	if action.call.Inspection && level != config.PermissionModeApproveAll {
		label = terminal.ApprovalInspection
	} else if result.record.Reason == "remembered_allow" {
		label = "approved_always"
	}
	setToolApprovalLabel(request, label)
	b.logToolApprovalApplied(ctx, scope, *request, result.record.DecidedBy)
	return nil
}

func (b *toolApprovalBridge) askHosted(
	ctx context.Context, scope tools.Scope, request *tools.CallRequest, view *tools.ToolView,
	prompt toolApprovalPromptPolicy, providerID string, call, operation tools.CallRequest,
	d tools.Descriptor, result *actionResult,
) error {
	remember := prompt.remember && !result.onceOnly
	if !result.onceOnly && b.consumeReachApproval(ctx, scope, request, d.ID) {
		return b.actions.answer(ctx, result.record, true)
	}
	if handled, err := b.consumeLocalToolApproval(ctx, scope, operation); handled {
		if err != nil {
			return err
		}
		request.PersonApproved = true
		setToolApprovalLabel(request, toolApprovalApprovedOnceLabel)
		return b.actions.answer(ctx, result.record, true)
	}
	if b.hold != nil {
		held, err := b.hold(ctx, scope, request, d, result.record)
		if held || err != nil {
			return err
		}
	}
	sessions, id, err := b.approvalSession(d.ID, call.SessionID, scope.SessionID)
	if err != nil {
		return err
	}
	response, err := b.requestSessionToolApproval(
		acp.WithHostedQuestion(ctx),
		sessions,
		id,
		providerID,
		call,
		d,
		view,
		remember,
	)
	if err != nil {
		return err
	}
	err = b.applyToolApprovalOutcome(ctx, scope, operation, d.ID, response.Outcome, remember)
	if err == nil || errors.Is(err, errToolApprovalRejected) {
		if recordErr := b.actions.answer(ctx, result.record, err == nil); recordErr != nil {
			return recordErr
		}
	}
	if err == nil {
		request.PersonApproved = true
		setToolApprovalLabel(request, toolApprovalOutcomeLabel(response.Outcome))
		b.logToolApprovalApplied(ctx, scope, *request, "permission_response")
	}
	return err
}

func (b *toolApprovalBridge) dispatchApprovedAction(
	ctx context.Context, scope tools.Scope, request *tools.CallRequest, d tools.Descriptor,
	level config.PermissionMode, action *boundAction,
) error {
	if action.facts.Denied || action.facts.Remembered == actiongate.DecisionReject ||
		level == config.PermissionModeDenyAll ||
		level.Rank() < 0 ||
		actiongate.Classify(action.call).Denied {
		return tools.ErrApprovalNoLongerValid
	}
	request.PersonApproved = true
	setToolApprovalLabel(request, toolApprovalApprovedOnceLabel)
	if b.operationState == nil {
		return tools.ErrApprovalNoLongerValid
	}
	return b.operationState.bindHostedOperation(ctx, scope, request, d, actiongate.Classify(action.call).Class, "")
}

func (b *toolApprovalBridge) boundHostedAction(
	ctx context.Context,
	scope tools.Scope,
	call tools.CallRequest,
	view *tools.ToolView,
	level config.PermissionMode,
) boundAction {
	d := view.Descriptor
	c := actiongate.Call{
		Tool:        d.ID.String(),
		Input:       call.Input,
		Payment:     d.Payment,
		Destructive: d.Destructive,
		RemoteTool:  d.Source.Kind == tools.SourceMCP || d.Source.Kind == tools.SourceExtension,
		ReadOnly:    tools.AccessOf(d) == tools.AccessRead && view.Decision.SourcePolicyResult != "approval_required",
		OwnWork: !view.Decision.ApprovalRequired && d.Source.Kind == tools.SourceBuiltin && !d.ReadOnly &&
			level != config.PermissionModeApproveAll,
		Outside: tools.OutsideCallerScope(ctx) || scope.ProfileSwitchAuthorized || call.ForwardComputer != "",
	}
	if !c.Outside && !view.Decision.ApprovalRequired && tools.BuiltinInputReadsOnly(d, call.Input) {
		c.ReadOnly, c.Destructive, c.OwnWork = true, false, false
	}
	if d.ID == tools.ToolIDTerminalExec {
		var input terminalExecInput
		if json.Unmarshal(call.Input, &input) == nil {
			c.Argv = append([]string{strings.TrimSpace(input.Command)}, input.Args...)
			if b.execScope != nil && !c.Outside {
				req := terminalInspectionRequest(scope, &call, input)
				c.Cwd, c.Roots = b.execScope(ctx, req)
			}
		}
	}
	if !c.Outside && view.AllowsInspection(ctx) {
		if !inspectionUnavailable(scope, &call, view) && localBrowserOpen(&call) {
			c.OwnWork = true
		} else {
			c.Inspection = b.inspectionInput(ctx, scope, &call)
		}
	}
	return boundAction{
		sensitive: call.SensitiveInputFields,
		sessionID: cmp.Or(call.SessionID, scope.SessionID), turnID: call.TurnID, call: c,
		facts: actiongate.Facts{Origin: actiongate.OriginHostedTool, Level: level,
			Denied: !view.Decision.Callable || call.ToolID != d.ID},
	}
}

func (b *toolApprovalBridge) rememberedAction(
	ctx context.Context,
	scope tools.Scope,
	call tools.CallRequest,
	d tools.Descriptor,
) (actiongate.Decision, error) {
	if b.grants == nil || (scope.WorkspaceID == "" && call.WorkspaceID == "") {
		return actiongate.DecisionNone, nil
	}
	key, err := toolApprovalGrantKey(scope, call, d.ID)
	if err != nil {
		return actiongate.DecisionNone, err
	}
	grant, found, err := b.grants.LookupApprovalGrant(ctx, key)
	if err != nil {
		return actiongate.DecisionNone, toolApprovalGrantBackendError(d.ID, err)
	}
	if !found {
		return actiongate.DecisionNone, nil
	}
	if grant.Decision == tools.ApprovalGrantReject {
		return actiongate.DecisionReject, nil
	}
	exact := tools.SessionContinueReplacesSource(d, call.Input) || d.ID == tools.ToolIDTerminalExec ||
		call.ForwardComputer != ""
	if grant.Decision == tools.ApprovalGrantAllow &&
		(!exact || grant.AgentName == key.AgentName && grant.InputDigest == key.InputDigest) {
		return actiongate.DecisionAllow, nil
	}
	return actiongate.DecisionNone, nil
}
