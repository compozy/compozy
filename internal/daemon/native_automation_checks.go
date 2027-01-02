package daemon

import (
	"context"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	automationpkg "github.com/compozy/compozy/internal/automation"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func nativeAutomationCheckAccess(id toolspkg.ToolID, scope toolspkg.Scope, check *automationpkg.Precheck) error {
	if scope.HumanOperator() || !automationpkg.NeedsPrecheckApproval(check) {
		return nil
	}
	denied := toolspkg.NewToolError(toolspkg.ErrorCodePrecheckNotApproved, id,
		"Only the operator can save this precheck.", toolspkg.ErrToolDenied, toolspkg.ReasonAutomationScopeForbidden)
	denied.HTTPStatus, denied.PublicMessage = 403, denied.Message
	return denied
}

func (n *daemonNativeTools) automationPrecheckTest(
	ctx context.Context, scope toolspkg.Scope, req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input automationJobIDInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	id, err := requiredNativeString(req.ToolID, daemonPayloadJobIDKey, input.JobID)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	readScope, err := n.nativeProfileReadScope(ctx, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	job, err := n.nativeAutomationJobForWorkspace(ctx, input.WorkspaceID, id, readScope)
	if err != nil {
		return toolspkg.ToolResult{}, nativeAutomationToolError(req.ToolID, err)
	}
	result, err := n.automationManager().TestPrecheck(ctx, job.ID)
	if err != nil {
		return toolspkg.ToolResult{}, nativeAutomationToolError(req.ToolID, err)
	}
	return structuredResult(contract.AutomationPrecheckPayload(result), result.Result)
}

func (n *daemonNativeTools) automationTriggerTemplates(
	ctx context.Context, scope toolspkg.Scope, req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input struct {
		Workspace string `json:"workspace,omitempty"`
	}
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	if _, err := n.nativeProfileReadScope(ctx, scope); err != nil {
		return toolspkg.ToolResult{}, err
	}
	templates, err := n.automationManager().
		TriggerTemplates(automationpkg.WithTemplateScope(ctx, scope.ProfileID, scope.WorkspaceID))
	if err != nil {
		return toolspkg.ToolResult{}, nativeAutomationToolError(req.ToolID, err)
	}
	return structuredResult(contract.AutomationTemplatePayloads(templates), "")
}

func (n *daemonNativeTools) automationDiscardedEvents(
	ctx context.Context, scope toolspkg.Scope, req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input struct {
		JobID     string `json:"job_id,omitempty"`
		TriggerID string `json:"trigger_id,omitempty"`
		Workspace string `json:"workspace,omitempty"`
	}
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	job, trigger := strings.TrimSpace(input.JobID), strings.TrimSpace(input.TriggerID)
	if (job == "") == (trigger == "") {
		return toolspkg.ToolResult{}, nativeAutomationValidationError(
			req.ToolID,
			errors.New("specify either job_id or trigger_id"),
		)
	}
	readScope, err := n.nativeProfileReadScope(ctx, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	query := automationpkg.RunQuery{ReadScope: readScope, JobID: job, TriggerID: trigger}
	if err := n.validateNativeAutomationRunTargets(ctx, input.Workspace, query); err != nil {
		return toolspkg.ToolResult{}, nativeAutomationToolError(req.ToolID, err)
	}
	events, err := n.automationManager().ListDiscardedEvents(ctx, job, trigger)
	if err != nil {
		return toolspkg.ToolResult{}, nativeAutomationToolError(req.ToolID, err)
	}
	result, err := structuredResult(contract.AutomationDiscardedPayloads(events), "")
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	result.Trust = toolspkg.ResultTrustUntrustedModel
	return result, nil
}
