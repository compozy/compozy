package daemon

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/uilocale"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/compozy/compozy/internal/worktree"
)

func (input sessionCreateInput) placementRequest(id string) contract.CreateSessionRequest {
	request := contract.CreateSessionRequest{
		Computer: input.Computer, AgentName: input.Agent, Name: input.Name, Workspace: input.Workspace,
		Worktree: input.Worktree, IdempotencyKey: id,
	}
	if input.NewWorktree != nil {
		request.NewWorktree = &contract.NewSessionWorktreeRequest{Name: input.NewWorktree.Name}
	}
	return request
}

// Filter before the first probe. A prompt-eligible denial is still a denial for Auto.
func (n *daemonNativeTools) placementReach(
	ctx context.Context,
	scope toolspkg.Scope,
	confined bool,
) func(remoteproto.ComputerID) bool {
	return func(id remoteproto.ComputerID) bool {
		if id == computers.LocalID {
			return true
		}
		if confined || scope.RemoteCaller != nil {
			return false
		}
		if scope.HumanOperator() && scope.SessionID == "" {
			return true
		}
		if n.deps.WorkspaceAccess == nil || scope.SessionID == "" {
			return false
		}
		actor := nativeCaseActor(scope)
		actor.Kind, actor.Operator = workspaceaccess.ActorAgentSession, false
		decision, err := n.deps.WorkspaceAccess.Authorize(ctx, workspaceaccess.Request{
			Actor:  actor,
			Target: workspaceaccess.TargetRef{Kind: workspaceaccess.TargetComputer, ComputerID: string(id)},
			Seam:   workspaceaccess.SeamTool,
		})
		return err == nil && decision.Allowed
	}
}

func (n *daemonNativeTools) autoSessionCreate(ctx context.Context, scope toolspkg.Scope, req toolspkg.CallRequest,
	input sessionCreateInput) (toolspkg.ToolResult, error) {
	if n.deps.Placement == nil || n.computersService() == nil || scope.RemoteCaller != nil {
		return toolspkg.ToolResult{}, forwardDenied(req.ToolID)
	}
	workspace, err := n.nativeWorkspaceID(ctx, req.ToolID, input.Workspace, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	profile, err := resolvePromptSkillsProfileName(ctx, n.deps.Profiles, scope.ProfileID)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	creator, err := n.sessionCreator(ctx, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	confined := creator.Limits != nil && creator.Limits.PathsMode != store.PermissionInherit
	input.Workspace = workspace
	if strings.TrimSpace(req.ToolCallID) == "" {
		req.ToolCallID = rand.Text()
	}
	request := input.placementRequest(req.ToolCallID)
	send := func(id remoteproto.ComputerID, placed *contract.CreateSessionRequest) (toolspkg.ToolResult, error) {
		target := input
		target.Workspace = placed.Workspace
		placement := core.NativeSessionPlacement{Placed: placed.Placed, ReservationID: placed.ReservationID}
		if id == computers.LocalID {
			placement.Owner = string(computers.LocalID)
			if confined && placement.Placed.Reason == "local_available" {
				placement.Placed.Reason = "not_permitted"
			}
			return n.placedSessionCreate(ctx, scope, req, target, placement)
		}
		target.Computer = ""
		body, err := json.Marshal(struct {
			Input     sessionCreateInput          `json:",inline"`
			Placement core.NativeSessionPlacement `json:",inline"`
			Profile   string                      `json:"profile,omitempty"`
			View      toolspkg.ResultView         `json:"result_view,omitempty"`
		}{target, placement, profile, req.View})
		if err != nil {
			return toolspkg.ToolResult{}, err
		}
		forwarded := req
		forwarded.Input = body
		return toolspkg.SendSessionCreate(context.WithValue(ctx, delegatedReachCheck{}, true), forwarded, id)
	}
	result, err := n.deps.Placement().
		PlaceNativeSession(ctx, scope, request, profile, n.placementReach(ctx, scope, confined), send)
	if _, ok := errors.AsType[*toolspkg.ToolError](err); ok {
		return result, err
	}
	if fault, ok := errors.AsType[*computers.Failure](err); ok {
		message := fault.Message
		if fault.Details[computers.AutoPlacement] == "load_balancing_disabled" {
			message = uilocale.Locale("").Text("native_placement_disabled")
		}
		failure := nativeComputerToolError(
			req.ToolID,
			toolspkg.ErrorCode(fault.Code),
			message,
			fault.Status,
			err,
		)
		err = forwardComputerDetails(failure, fault.Details)
	}
	return result, err
}

func (n *daemonNativeTools) placedSessionCreate(ctx context.Context, scope toolspkg.Scope, req toolspkg.CallRequest,
	input sessionCreateInput, placement core.NativeSessionPlacement) (toolspkg.ToolResult, error) {
	if n.deps.Placement == nil {
		return toolspkg.ToolResult{}, forwardDenied(req.ToolID)
	}
	if placement.Owner != string(computers.LocalID) && input.NewWorktree != nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), worktree.MoveProjectTimeout)
		defer cancel()
	}
	return n.deps.Placement().AcceptNativeSession(ctx, scope, input.placementRequest(req.ToolCallID), placement,
		func(admitted context.Context, p store.ComputerPlacement, accepted func(*session.Info)) (toolspkg.ToolResult, error) {
			return n.acceptNativeSession(admitted, scope, req, input, p, accepted)
		}, func(info *session.Info) (toolspkg.ToolResult, error) {
			return n.nativeCreatedSessionResult(ctx, scope, req.View, info)
		})
}
