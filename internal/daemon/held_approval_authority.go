package daemon

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"strings"

	"github.com/compozy/compozy/internal/actiongate"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/tools"
)

type heldAuthority struct {
	actions  *daemonActionGate
	bridge   *toolApprovalBridge
	instance func(context.Context, string) (agentinstance.Instance, error)
}

func bindHeldAuthorizer(state *bootState, coordinator tools.ApprovalCoordinator) {
	setter, ok := coordinator.(interface {
		SetHeldAuthorizer(func(context.Context, *tools.ApprovalStatus, tools.ApprovalResolution) error)
	})
	provider, available := state.registry.(instanceRepositoryProvider)
	if !ok || !available || state.actions == nil {
		return
	}
	auth := heldAuthority{actions: state.actions, bridge: state.heldApprovalBridge, instance: provider.Instances().Get}
	setter.SetHeldAuthorizer(auth.authorize)
}

// Both refusal and approval exercise authority over a child. Cancellation only withdraws a request.
func (a heldAuthority) authorize(
	ctx context.Context,
	status *tools.ApprovalStatus,
	resolution tools.ApprovalResolution,
) error {
	id, ok := strings.CutPrefix(resolution.DecidedBy, "session:")
	if !ok || !status.Origin.Held() || len(resolution.Edits) > 0 ||
		!session.CanAccessHeldApproval(ctx, a.actions.status, id, status.SessionID) {
		return tools.ErrApprovalUnauthorized
	}
	if resolution.Outcome == tools.ApprovalCanceled {
		return nil
	}
	if id == status.SessionID ||
		(resolution.Outcome != tools.ApprovalApproved && resolution.Outcome != tools.ApprovalDenied) {
		return tools.ErrApprovalUnauthorized
	}
	info, err := a.actions.status(ctx, id)
	if err != nil || invalidHeldCaller(info, id, status) {
		return tools.ErrApprovalUnauthorized
	}
	instance, err := a.instance(ctx, info.InstanceID)
	if err != nil || instance.MainSessionID != id || instance.ArchivedAt != nil {
		return tools.ErrApprovalUnauthorized
	}
	action, err := a.action(ctx, info, status)
	if err != nil {
		return err
	}
	action.requesterID = status.SessionID
	result, err := a.actions.decide(ctx, action)
	if err != nil {
		return err
	}
	if result.record.Verdict != string(actiongate.Run) {
		return tools.ErrApprovalUnauthorized
	}
	return nil
}

func invalidHeldCaller(info *session.Info, id string, status *tools.ApprovalStatus) bool {
	return info == nil || info.ID != id || info.InstanceID == "" ||
		info.ProfileID != status.ProfileID || info.WorkspaceID != status.WorkspaceID
}

func (a heldAuthority) action(
	ctx context.Context,
	info *session.Info,
	status *tools.ApprovalStatus,
) (boundAction, error) {
	level := config.PermissionMode(info.EffectivePermissions)
	if status.Origin == tools.ApprovalOriginProviderRequest {
		var payload struct {
			Kind          string `json:"kind"`
			Inspection    bool   `json:"inspection"`
			Escalated     bool   `json:"escalated"`
			ContainedEdit bool   `json:"contained_edit"`
			Cwd           string `json:"cwd"`
		}
		if json.Unmarshal(status.Target.Payload, &payload) != nil ||
			status.Target.Kind != tools.ApprovalTargetProviderAction ||
			status.Target.ToolID.String() != "acp__"+cmp.Or(payload.Kind, "other") ||
			status.ExecutorKey != status.Target.ToolID.String() {
			return boundAction{}, tools.ErrApprovalUnauthorized
		}
		return boundAction{
			sessionID: info.ID,
			turnID:    info.ActiveTurnID,
			facts: actiongate.Facts{
				Origin:            actiongate.OriginProviderRequest,
				Level:             level,
				ProviderEscalated: payload.Escalated,
			},
			call: actiongate.Call{Tool: status.Target.ToolID.String(), Kind: payload.Kind, Input: status.Args,
				Inspection: payload.Inspection, ContainedEdit: payload.ContainedEdit, Cwd: payload.Cwd},
		}, nil
	}
	if a.bridge == nil || a.bridge.registry == nil || status.Target.Kind != tools.ApprovalTargetTool ||
		status.ExecutorKey != status.Target.ToolID.String() {
		return boundAction{}, tools.ErrApprovalUnauthorized
	}
	scope := tools.Scope{
		SessionID:   info.ID,
		AgentName:   info.AgentName,
		ProfileID:   info.ProfileID,
		WorkspaceID: info.WorkspaceID,
	}
	view, err := a.bridge.registry.Get(ctx, scope, status.Target.ToolID)
	if err != nil {
		return boundAction{}, err
	}
	if mode := config.PermissionMode(view.Decision.SystemPermissionMode); mode.Rank() < level.Rank() {
		level = mode
	}
	call := tools.CallRequest{
		ToolID:      status.Target.ToolID,
		Input:       status.Args,
		SessionID:   info.ID,
		TurnID:      info.ActiveTurnID,
		AgentName:   info.AgentName,
		WorkspaceID: info.WorkspaceID,
		ProfileID:   info.ProfileID,
	}
	action := a.bridge.boundHostedAction(ctx, scope, call, &view, level)
	call.Input = tools.ApprovalOperationInput(view.Descriptor, call.Input)
	action.facts.Remembered, err = a.bridge.rememberedAction(ctx, scope, call, view.Descriptor)
	return action, err
}
