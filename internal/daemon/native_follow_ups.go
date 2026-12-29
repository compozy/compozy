package daemon

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/followups"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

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
		return result, nativeInputError(req.ToolID, errors.New("Specify an agent or instance ID."))
	}
	query, err := n.nativeInstanceQuery(ctx, scope, &input, actor, action)
	if err != nil {
		return result, err
	}
	instance, err := nativeInstanceTarget(ctx, api, actor, input.ID, query)
	if err != nil {
		return result, err
	}
	if err := n.authorizeNativeInstanceAction(ctx, api, scope, actor, instance, input, action); err != nil {
		return result, err
	}
	if req.ToolID == toolspkg.ToolIDFollowUpList {
		rows, err := api.FollowUps.List(ctx, followups.Filter{InstanceID: instance.ID, State: list.State})
		if err != nil {
			return result, err
		}
		if rows == nil {
			rows = []followups.Item{}
		}
		return structuredResult(contract.FollowUpsResponse{FollowUps: rows}, "Follow-ups")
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
	if errors.Is(err, followups.ErrForbidden) {
		denied := toolspkg.NewToolError("person_only", req.ToolID, "Only the operator can dismiss a follow-up.", err)
		denied.HTTPStatus, denied.PublicMessage = 403, denied.Message
		return result, denied
	}
	if err != nil {
		return result, err
	}
	return structuredResult(contract.FollowUpResponse{FollowUp: item}, "Follow-up")
}
