package daemon

import (
	"context"
	"encoding/json/v2"
	"errors"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/actiongate"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/tools"
)

func (n *daemonNativeTools) heldCaller(
	scope tools.Scope,
	id tools.ToolID,
) (tools.HeldApprovalCoordinator, string, error) {
	caller := scope.SenderKey()
	if scope.AgentShell {
		caller = strings.TrimSpace(scope.ShellSessionID)
	}
	if caller == "" || scope.RemoteCaller != nil || scope.HumanOperator() {
		return nil, "", heldToolError(id, tools.ErrApprovalUnauthorized)
	}
	if n.deps.HeldApprovals != nil && n.deps.Sessions != nil {
		if coordinator := n.deps.HeldApprovals(); coordinator != nil {
			return coordinator, caller, nil
		}
	}
	return nil, "", nativeCommandDependencyError(id, "Pending approvals are unavailable.")
}

type heldApprovalSummary struct {
	ApprovalID  string       `json:"approval_id"`
	SessionID   string       `json:"session_id"`
	ToolID      tools.ToolID `json:"tool_id"`
	Title       string       `json:"title"`
	Subject     string       `json:"subject,omitempty"`
	Reason      string       `json:"reason"`
	RequestedAt time.Time    `json:"requested_at"`
	ExpiresAt   time.Time    `json:"expires_at"`
}

func (n *daemonNativeTools) approvalList(
	ctx context.Context,
	scope tools.Scope,
	req tools.CallRequest,
) (tools.ToolResult, error) {
	coordinator, caller, err := n.heldCaller(scope, req.ToolID)
	if err != nil {
		return tools.ToolResult{}, err
	}
	ctx = tools.WithApprovalProfile(ctx, scope.ProfileID)
	statuses, err := coordinator.List(ctx, tools.ApprovalFilter{State: string(tools.ApprovalPending)})
	if err != nil {
		return tools.ToolResult{}, heldToolError(req.ToolID, err)
	}
	approvals := make([]heldApprovalSummary, 0)
	for i := range statuses {
		status := &statuses[i]
		if !status.Origin.Held() || status.ApprovalStatus != tools.ApprovalPending ||
			!session.CanAccessHeldApproval(ctx, n.deps.Sessions.Status, caller, status.SessionID) {
			continue
		}
		var detail struct {
			Title   string `json:"title"`
			Subject string `json:"subject"`
			Reason  string `json:"reason"`
		}
		summary := heldApprovalSummary{
			ApprovalID: status.ApprovalID, SessionID: status.SessionID, ToolID: status.Target.ToolID,
			RequestedAt: status.RequestedAt, ExpiresAt: status.ExpiresAt,
		}
		if json.Unmarshal(status.Target.Payload, &detail) == nil {
			if actiongate.ValidSubject(detail.Subject) {
				summary.Subject = actiongate.RedactText(detail.Subject)
			}
			summary.Title = actiongate.RedactText(detail.Title)
			summary.Reason = actiongate.RedactText(detail.Reason)
		}
		approvals = append(approvals, summary)
	}
	return structuredResult(map[string]any{"approvals": approvals}, "Pending approvals")
}

func (n *daemonNativeTools) approvalCancel(
	ctx context.Context,
	scope tools.Scope,
	req tools.CallRequest,
) (tools.ToolResult, error) {
	var input struct {
		ApprovalID string `json:"approval_id"`
	}
	if err := decodeNativeInput(req, &input); err != nil {
		return tools.ToolResult{}, err
	}
	return n.resolveHeld(ctx, scope, req.ToolID, input.ApprovalID, "", tools.ApprovalCanceled)
}

func (n *daemonNativeTools) approveHeld(
	ctx context.Context,
	scope tools.Scope,
	id tools.ToolID,
	input nativeSessionApproveInput,
) (tools.ToolResult, error) {
	var outcome tools.ApprovalOutcome
	switch strings.TrimSpace(input.Decision) {
	case "allow-once":
		outcome = tools.ApprovalApproved
	case "reject-once":
		outcome = tools.ApprovalDenied
	default:
		return tools.ToolResult{}, nativeCommandInvalidInputError(
			id,
			"Use allow-once or reject-once for a held action.",
		)
	}
	if input.RequestID != "" {
		return tools.ToolResult{}, nativeCommandInvalidInputError(id, "Specify either request_id or approval_id.")
	}
	return n.resolveHeld(ctx, scope, id, input.ApprovalID, input.SessionID, outcome)
}

func (n *daemonNativeTools) resolveHeld(
	ctx context.Context,
	scope tools.Scope,
	id tools.ToolID,
	approvalID, target string,
	outcome tools.ApprovalOutcome,
) (tools.ToolResult, error) {
	coordinator, caller, err := n.heldCaller(scope, id)
	if err != nil {
		return tools.ToolResult{}, err
	}
	approvalID, err = requiredNativeString(id, daemonPayloadApprovalIDKey, approvalID)
	if err != nil {
		return tools.ToolResult{}, err
	}
	ctx = tools.WithApprovalProfile(ctx, scope.ProfileID)
	status, err := coordinator.Status(ctx, approvalID)
	if err != nil {
		return tools.ToolResult{}, heldToolError(id, err)
	}
	if !status.Origin.Held() || target != "" && status.SessionID != target ||
		!session.CanAccessHeldApproval(ctx, n.deps.Sessions.Status, caller, status.SessionID) ||
		(outcome != tools.ApprovalCanceled && status.SessionID == caller) {
		return tools.ToolResult{}, heldToolError(id, tools.ErrApprovalUnauthorized)
	}
	err = coordinator.ResolveWith(
		ctx,
		approvalID,
		tools.ApprovalResolution{Outcome: outcome, DecidedBy: "session:" + caller},
	)
	if err != nil {
		return tools.ToolResult{}, heldToolError(id, err)
	}
	payload := map[string]any{
		daemonPayloadApprovalIDKey: approvalID,
		nativePayloadOutcomeKey:    "applied",
		"decision":                 "reject-once",
	}
	switch outcome {
	case tools.ApprovalCanceled:
		payload = map[string]any{daemonPayloadApprovalIDKey: approvalID, nativePayloadOutcomeKey: "canceled"}
	case tools.ApprovalApproved:
		payload["decision"] = "allow-once"
	}
	return structuredResult(payload, string(outcome))
}

func heldToolError(id tools.ToolID, err error) error {
	switch {
	case errors.Is(err, tools.ErrApprovalUnauthorized), errors.Is(err, tools.ErrApprovalNotFound):
		return tools.NewToolError(
			tools.ErrorCodeDenied,
			id,
			"This session cannot access the held action.",
			tools.ErrToolDenied,
			tools.ReasonPolicyDenied,
		)
	case errors.Is(err, tools.ErrApprovalTerminal):
		return nativeCommandInvalidInputError(id, "The held action already has a decision.")
	default:
		return nativeCommandDependencyError(id, "Pending approvals are unavailable.")
	}
}
