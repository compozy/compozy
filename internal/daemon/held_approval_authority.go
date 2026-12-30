package daemon

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/actiongate"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/tools"
)

type delegatedReachCheck struct{}

type heldAuthority struct {
	recheck  func(context.Context, acp.ProviderAction, []string) (acp.ProviderAction, error)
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
	if manager, ok := state.sessions.(*session.Manager); ok {
		auth.recheck = manager.CheckHeldProviderAction
	}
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
		return a.providerAction(ctx, info, status, level)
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
	registry, ok := a.bridge.registry.(*tools.RuntimeRegistry)
	if !ok {
		return boundAction{}, tools.ErrApprovalUnauthorized
	}
	ctx = context.WithValue(ctx, delegatedReachCheck{}, true)
	ctx, err = registry.AuthorizeHeldInput(ctx, scope, view.Descriptor, &call)
	if err != nil {
		return boundAction{}, tools.ErrApprovalUnauthorized
	}
	prompt, err := terminalApprovalPromptPolicy(call, status.Target.ToolID)
	if err != nil {
		return boundAction{}, tools.ErrApprovalUnauthorized
	}
	action := a.bridge.boundHostedAction(ctx, scope, call, &view, level)
	call.Input = tools.ApprovalOperationInput(view.Descriptor, call.Input)
	action.facts.Remembered, err = a.bridge.rememberedAction(ctx, scope, call, view.Descriptor)
	if prompt.force && action.facts.Remembered == actiongate.DecisionAllow {
		action.facts.Remembered = actiongate.DecisionNone
	}
	return action, err
}

func (a heldAuthority) providerAction(
	ctx context.Context, info *session.Info, status *tools.ApprovalStatus, level config.PermissionMode,
) (boundAction, error) {
	var payload struct {
		Kind             string   `json:"kind"`
		ToolName         string   `json:"tool_name"`
		Escalated        bool     `json:"escalated"`
		Cwd              string   `json:"cwd"`
		Paths            []string `json:"paths"`
		PathsUnavailable bool     `json:"paths_unavailable"`
	}
	if a.recheck == nil || json.Unmarshal(status.Target.Payload, &payload) != nil ||
		payload.PathsUnavailable || status.Target.Kind != tools.ApprovalTargetProviderAction ||
		status.Target.ToolID.String() != "acp__"+cmp.Or(payload.Kind, "other") ||
		status.ExecutorKey != status.Target.ToolID.String() {
		return boundAction{}, tools.ErrApprovalUnauthorized
	}
	checked, err := a.recheck(ctx, acp.ProviderAction{
		SessionID: info.ID, TurnID: info.ActiveTurnID, Level: level, Kind: payload.Kind, ToolName: payload.ToolName,
		Cwd: payload.Cwd, Input: status.Args, Escalated: payload.Escalated,
	}, payload.Paths)
	if err != nil {
		return boundAction{}, tools.ErrApprovalUnauthorized
	}
	return boundProviderAction(checked), nil
}
