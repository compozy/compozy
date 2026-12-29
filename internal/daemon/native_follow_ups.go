package daemon

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/followups"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

const missingInstanceTargetMessage = "Specify an agent or instance ID."

type followUpTarget struct {
	InstanceID string `json:"instance_id"`
	Agent      string `json:"agent"`
	Workspace  string `json:"workspace"`
}

func (n *daemonNativeTools) followUpCall(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (result toolspkg.ToolResult, callErr error) {
	api := n.deps.AgentInstances()
	if api == nil || api.FollowUps == nil {
		return result, nativeUnavailableError(req.ToolID, "Follow-ups are unavailable.")
	}
	actor, err := n.nativeInstanceActor(ctx, scope)
	if err != nil {
		return result, err
	}
	defer func() { callErr = nativeInstanceError(req.ToolID, callErr, api.MaxActiveInstances) }()
	var list struct {
		followUpTarget
		State string `json:"state"`
	}
	var add struct {
		followUpTarget
		contract.AddFollowUpRequest
	}
	var update struct {
		followUpTarget
		FollowUpID string `json:"follow_up_id"`
		contract.UpdateFollowUpRequest
	}
	var target followUpTarget
	action := "follow_up_write"
	switch req.ToolID {
	case toolspkg.ToolIDFollowUpList:
		if err := decodeNativeInput(req, &list); err != nil {
			return result, err
		}
		target, action = list.followUpTarget, nativeInstanceActionReports
	case toolspkg.ToolIDFollowUpAdd:
		if err := decodeNativeInput(req, &add); err != nil {
			return result, err
		}
		target = add.followUpTarget
	case toolspkg.ToolIDFollowUpUpdate:
		if err := decodeNativeInput(req, &update); err != nil {
			return result, err
		}
		target = update.followUpTarget
	default:
		return result, agentinstance.ErrForbidden
	}
	if scope.AllProfiles && action != nativeInstanceActionReports {
		return result, agentinstance.ErrForbidden
	}
	input := nativeInstanceInput{ID: target.InstanceID, Agent: target.Agent, Workspace: target.Workspace}
	if err := input.applyScope(scope, req.ToolID); err != nil {
		return result, err
	}
	if input.ID == "" && input.Agent == "" {
		return result, nativeCommandInvalidInputError(req.ToolID, missingInstanceTargetMessage)
	}
	instance, err := n.authorizedInstanceTarget(ctx, api, scope, actor, input, action)
	if err != nil {
		return result, err
	}
	if req.ToolID == toolspkg.ToolIDFollowUpList {
		return listNativeFollowUps(ctx, api, instance.ID, list.State)
	}
	if instance.ArchivedAt != nil {
		return result, agentinstance.ErrNotFound
	}
	var item followups.Item
	if req.ToolID == toolspkg.ToolIDFollowUpAdd {
		item, err = api.FollowUps.Add(ctx, add.Input(instance.ID))
	} else {
		item, err = api.FollowUps.Update(ctx, update.Input(instance.ID, update.FollowUpID, !scope.HumanOperator()))
	}
	return nativeFollowUpResult(req.ToolID, item, err)
}

func nativeFollowUpResult(toolID toolspkg.ToolID, item followups.Item, err error) (toolspkg.ToolResult, error) {
	if errors.Is(err, followups.ErrEvidenceRequired) {
		missing := toolspkg.NewToolError("follow_up_evidence_required", toolID, followups.EvidenceRequiredMessage, err)
		missing.HTTPStatus, missing.PublicMessage = 400, missing.Message
		return toolspkg.ToolResult{}, missing
	}
	if errors.Is(err, followups.ErrForbidden) {
		denied := toolspkg.NewToolError("person_only", toolID, "Only the operator can dismiss a follow-up.", err)
		denied.HTTPStatus, denied.PublicMessage = 403, denied.Message
		return toolspkg.ToolResult{}, denied
	}
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	return structuredResult(contract.FollowUpResponse{FollowUp: item}, "Follow-up")
}

func listNativeFollowUps(
	ctx context.Context, api *core.AgentInstanceAPI, instanceID, state string,
) (toolspkg.ToolResult, error) {
	rows, err := api.FollowUps.List(ctx, followups.Filter{InstanceID: instanceID, State: state})
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	if rows == nil {
		rows = []followups.Item{}
	}
	return structuredResult(contract.FollowUpsResponse{FollowUps: rows}, "Follow-ups")
}

func (n *daemonNativeTools) authorizedInstanceTarget(
	ctx context.Context, api *core.AgentInstanceAPI, scope toolspkg.Scope, actor workspaceaccess.ActorRef,
	input nativeInstanceInput, action string,
) (agentinstance.Instance, error) {
	query, err := n.nativeInstanceQuery(ctx, scope, &input, actor, action)
	if err != nil {
		return agentinstance.Instance{}, err
	}
	instance, err := nativeInstanceTarget(ctx, api, actor, input.ID, query)
	if err != nil {
		return agentinstance.Instance{}, err
	}
	if err := n.authorizeNativeInstanceAction(ctx, api, scope, actor, instance, input, action); err != nil {
		return agentinstance.Instance{}, err
	}
	return instance, nil
}
