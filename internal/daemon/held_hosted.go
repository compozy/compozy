package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"uuid"

	"github.com/compozy/compozy/internal/actiongate"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/operations"
	"github.com/compozy/compozy/internal/tools"
)

type hostedApprovalTarget struct {
	Subject         string           `json:"subject,omitempty"`
	WorktreeID      string           `json:"worktree_id,omitempty"`
	ExtensionID     string           `json:"extension_id,omitempty"`
	PinnedView      tools.ResultView `json:"pinned_view,omitempty"`
	Title           string           `json:"title"`
	Reason          string           `json:"reason"`
	TurnID          string           `json:"turn_id,omitempty"`
	ToolCallID      string           `json:"tool_call_id"`
	RunID           string           `json:"run_id,omitempty"`
	Generation      int64            `json:"generation,omitempty"`
	AgentName       string           `json:"agent_name"`
	ActorKind       string           `json:"actor_kind,omitempty"`
	Automation      bool             `json:"automation,omitempty"`
	RoutedBy        tools.ToolID     `json:"routed_by,omitempty"`
	CallerWorkspace string           `json:"caller_workspace"`
}

type holdHostedFunc func(
	context.Context, tools.Scope, *tools.CallRequest, tools.Descriptor, agentinstance.ActionDecision,
) (bool, error)

func (s *bootState) holdHostedApproval(
	ctx context.Context,
	scope tools.Scope,
	req *tools.CallRequest,
	d tools.Descriptor,
	decision agentinstance.ActionDecision,
) (bool, error) {
	if !req.CanHoldApproval() || req.ToolID == tools.ToolIDTerminalRequestInput || len(req.SensitiveInputFields) > 0 ||
		req.ApprovalToken != "" {
		return false, nil
	}
	owner := decision.InstanceID
	if owner == "" {
		provider, ok := s.registry.(instanceRepositoryProvider)
		if !ok {
			return false, nil
		}
		var err error
		owner, err = provider.Instances().OriginatingInstanceID(ctx, req.SessionID)
		if err != nil {
			return false, err
		}
		if owner == "" {
			return false, nil
		}
	}
	if tools.CannotDeferApproval(req.Input) {
		return false, nil
	}
	if s.approvalCoordinator == nil {
		return false, tools.ErrApprovalInvalid
	}
	target := hostedApprovalTarget{
		Title: actiongate.RedactText(toolApprovalTitle(d)), Reason: actiongate.RedactText(decision.Reason),
		TurnID: req.TurnID, ToolCallID: req.ToolCallID, RunID: scope.RunID, Generation: scope.Generation,
		AgentName: scope.AgentName, ActorKind: scope.ActorKind, Automation: scope.Automation,
		RoutedBy: req.RoutedBy, CallerWorkspace: scope.WorkspaceID,
	}
	target.Subject = decision.Subject
	target.WorktreeID = req.TrustedWorktreeID
	target.ExtensionID = d.Backend.ExtensionID
	target.PinnedView = req.PinnedView
	if target.TurnID == "" {
		target.TurnID = s.hostedComponentTurnID(ctx, req.SessionID, scope.RunID, scope.Generation)
	}
	payload, err := json.Marshal(target)
	if err != nil {
		return false, err
	}
	ticket, err := s.approvalCoordinator.Begin(tools.WithApprovalProfile(ctx, scope.ProfileID), tools.ApprovalRequest{
		Origin:      tools.ApprovalOriginHostedTool,
		ProfileID:   scope.ProfileID,
		WorkspaceID: req.WorkspaceID,
		InvocationID: uuid.NewV4().
			String(),
		SessionID:     req.SessionID,
		InstanceID:    owner,
		ExecutorKey:   string(req.ToolID),
		EditableInput: tools.EditableInputFields(d, req.Input),
		Args:          req.Input,
		Target:        tools.ApprovalTarget{Kind: tools.ApprovalTargetTool, ToolID: req.ToolID, Payload: payload},
		ExpiresAt:     time.Now().UTC().Add(s.currentConfig().Agents.AlwaysOn.HoldTimeout),
	})
	if errors.Is(err, tools.ErrCannotDeferSecrets) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, req.HoldApproval(ticket)
}

type hostedApprovalDispatcher struct{ state *bootState }

func (d hostedApprovalDispatcher) DispatchApproval(
	ctx context.Context,
	status *tools.ApprovalStatus,
) (json.RawMessage, error) {
	var target hostedApprovalTarget
	if status.Origin != tools.ApprovalOriginHostedTool || status.Target.Kind != tools.ApprovalTargetTool ||
		status.ExecutorKey != string(status.Target.ToolID) || status.ApprovalStatus != tools.ApprovalApproved ||
		status.ExecutionStatus != tools.ApprovalDispatching || status.DispatchStartedAt != nil ||
		json.Unmarshal(status.Target.Payload, &target) != nil {
		return nil, tools.ErrApprovalNoLongerValid
	}
	digest, err := tools.HeldInputDigest(status.Args)
	if err != nil || digest != status.InputDigest {
		return nil, tools.ErrApprovalNoLongerValid
	}
	scope := tools.Scope{
		ProfileID:   status.ProfileID,
		WorkspaceID: target.CallerWorkspace,
		SessionID:   status.SessionID,
		RunID:       target.RunID,
		Generation:  target.Generation,
		AgentName:   target.AgentName,
		ActorKind:   target.ActorKind,
		Automation:  target.Automation,
	}
	call := tools.CallRequest{
		ToolID:            status.Target.ToolID,
		Input:             status.Args,
		ToolCallID:        target.ToolCallID,
		TurnID:            target.TurnID,
		TrustedWorktreeID: target.WorktreeID,
		ExpectedExtension: target.ExtensionID,
		PinnedView:        target.PinnedView,
		WorkspaceID:       status.WorkspaceID,
		RoutedBy:          target.RoutedBy,
		CorrelationID:     status.ApprovalID,
	}
	claimed := false
	claim := func(ctx context.Context, markSent func() error) error {
		if err := d.checkOwner(ctx, status); err != nil {
			return err
		}
		if markSent == nil {
			return tools.ErrApprovalInvalid
		}
		if err := markSent(); err != nil {
			return err
		}
		claimed = true
		return nil
	}
	ctx = tools.WithApprovalProfile(ctx, status.ProfileID)
	if err := d.checkOwner(ctx, status); err != nil {
		return nil, err
	}
	result, err := tools.DispatchApproved(ctx, d.state.toolRegistry, scope, call, claim)
	if claimed && errors.Is(err, operations.ErrUncertain) {
		data, encodeErr := json.Marshal(result)
		return data, errors.Join(err, encodeErr)
	}
	if !claimed && !result.CachedOperation {
		if errors.Is(err, tools.ErrApprovalDispatchFenced) {
			return nil, tools.ErrApprovalDispatchFenced
		}
		return nil, tools.ErrApprovalNoLongerValid
	}
	if err != nil {
		return nil, err
	}
	return json.Marshal(result)
}

func (d hostedApprovalDispatcher) checkOwner(ctx context.Context, status *tools.ApprovalStatus) error {
	provider, ok := d.state.registry.(instanceRepositoryProvider)
	if !ok {
		return tools.ErrApprovalNoLongerValid
	}
	repo := provider.Instances()
	owner, err := repo.OriginatingInstanceID(ctx, status.SessionID)
	if err != nil || owner == "" || owner != status.InstanceID {
		return tools.ErrApprovalNoLongerValid
	}
	instance, err := repo.Get(ctx, owner)
	if err != nil || instance.ProfileID != status.ProfileID || instance.ArchivedAt != nil ||
		instance.State == nativeInstanceStateArchived {
		return tools.ErrApprovalNoLongerValid
	}
	return nil
}
