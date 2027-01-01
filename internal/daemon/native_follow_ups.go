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
	if err != nil {
		return toolspkg.ToolResult{}, nativeFollowUpError(toolID, err)
	}
	return structuredResult(contract.FollowUpResponse{FollowUp: item}, "Follow-up")
}

func nativeFollowUpError(toolID toolspkg.ToolID, err error) error {
	var code toolspkg.ErrorCode
	var status int
	var message string
	switch {
	case errors.Is(err, followups.ErrNeedsPerson):
		code, status, message = "follow_up_needs_person", 403, followups.NeedsPersonMessage
	case errors.Is(err, followups.ErrEvidenceRequired):
		code, status, message = "follow_up_evidence_required", 400, followups.EvidenceRequiredMessage
	case errors.Is(err, followups.ErrForbidden):
		code, status, message = "person_only", 403, "Only the operator can dismiss a follow-up."
	case errors.Is(err, followups.ErrInvalid):
		code, status, message = toolspkg.ErrorCodeInvalidInput, 400, "The follow-up is invalid."
	case errors.Is(err, followups.ErrConflict):
		code, status, message = toolspkg.ErrorCodeConflict, 409, "The follow-up changed."
	case errors.Is(err, followups.ErrNotFound):
		code, status, message = toolspkg.ErrorCodeNotFound, 404, "The follow-up was not found."
	default:
		return err
	}
	failure := toolspkg.NewToolError(code, toolID, message, err)
	failure.HTTPStatus, failure.PublicMessage = status, message
	return failure
}

func listNativeFollowUps(
	ctx context.Context, api *core.AgentInstanceAPI, instanceID, state string,
) (toolspkg.ToolResult, error) {
	rows, err := api.FollowUps.List(ctx, followups.Filter{InstanceID: instanceID, State: state})
	if err != nil {
		return toolspkg.ToolResult{}, nativeFollowUpError(toolspkg.ToolIDFollowUpList, err)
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
