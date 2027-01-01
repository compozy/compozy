package daemon

import (
	"context"
	"errors"
	"strings"

	sessionpkg "github.com/compozy/compozy/internal/session"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func (n *daemonNativeTools) terminalCaller(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (terminalpkg.Actor, error) {
	if scope.RemoteCaller != nil {
		return remoteTerminalActor(scope, req.ToolID)
	}
	if scope.HumanOperator() {
		return terminalpkg.Actor{}, terminalSessionDeniedError(
			req.ToolID,
			"A terminal tool requires an active agent session.",
		)
	}
	profileID := scope.ProfileID
	if scope.ProfileSwitchAuthorized {
		profileID = req.ProfileID
	}
	return n.nativeTerminalActor(ctx, strings.TrimSpace(scope.WorkspaceID), strings.TrimSpace(profileID), req)
}

// nativeTerminalActor checks the current session for both prompt runs and durable approvals.
func (n *daemonNativeTools) nativeTerminalActor(
	ctx context.Context,
	workspaceID string,
	profileID string,
	req toolspkg.CallRequest,
) (terminalpkg.Actor, error) {
	sessionID := strings.TrimSpace(req.SessionID)
	runID := strings.TrimSpace(req.RunID)
	held := heldRunFor(ctx, &req)
	if sessionID == "" || held == nil && (runID == "" || req.Generation <= 0) {
		return terminalpkg.Actor{}, terminalSessionDeniedError(
			req.ToolID,
			"terminal action has incomplete prompt run identity",
		)
	}
	info, err := n.terminalActorSession(ctx, sessionID, req.ToolID)
	if err != nil {
		return terminalpkg.Actor{}, err
	}
	var active sessionpkg.PromptRunIdentity
	if held != nil {
		active, err = held.identity(info)
		runID, req.Generation = active.RunID, active.Generation
	} else {
		active, err = n.deps.Sessions.ActivePromptRun(ctx, sessionID)
	}
	if err != nil {
		if errors.Is(err, sessionpkg.ErrPromptNotActive) {
			return terminalpkg.Actor{}, terminalSessionDeniedError(
				req.ToolID,
				"terminal action requires an active prompt run",
			)
		}
		return terminalpkg.Actor{}, err
	}
	req.SessionID, req.RunID = sessionID, runID
	if err := validateTerminalRun(
		&active,
		&req,
		workspaceID,
		profileID,
		info.RuntimeGeneration,
		held != nil,
	); err != nil {
		return terminalpkg.Actor{}, err
	}
	agentName := strings.TrimSpace(req.AgentName)
	if agentName == "" {
		agentName = strings.TrimSpace(info.AgentName)
	}
	if agentName == "" {
		return terminalpkg.Actor{}, terminalSessionDeniedError(req.ToolID, "terminal agent identity is unavailable")
	}
	return terminalpkg.Actor{
		Kind: terminalpkg.ActorKindAgent, ID: agentName, ProfileID: profileID,
		SessionID: sessionID, RunID: runID, TurnID: req.TurnID, Generation: req.Generation,
	}, nil
}

// The source daemon checks the remote run. Its session ID must never bind a local process.
func remoteTerminalActor(scope toolspkg.Scope, id toolspkg.ToolID) (terminalpkg.Actor, error) {
	caller := scope.RemoteCaller
	if caller == nil || strings.TrimSpace(caller.SessionID) == "" || strings.TrimSpace(caller.AgentName) == "" ||
		(strings.TrimSpace(caller.ComputerID) == "" && strings.TrimSpace(caller.DeviceID) == "") {
		return terminalpkg.Actor{}, terminalSessionDeniedError(
			id,
			"The remote terminal caller has an incomplete identity.",
		)
	}
	owner := terminalpkg.RemoteOwner{ComputerName: caller.DisplayName}
	if caller.ComputerID != "" {
		owner.ComputerID, owner.AgentName = caller.ComputerID, caller.AgentName
		owner.SessionID, owner.Title = caller.SessionID, caller.Title
	}
	return terminalpkg.Actor{
		Kind: terminalpkg.ActorKindRemoteAgent, ID: caller.AgentName, ProfileID: scope.ProfileID,
		SenderKey: scope.SenderKey(), Remote: &owner, RemoteVerified: !caller.VerifiedAt.IsZero(),
	}, nil
}

func (n *daemonNativeTools) terminalActorSession(
	ctx context.Context,
	sessionID string,
	id toolspkg.ToolID,
) (*sessionpkg.Info, error) {
	if n.deps.Sessions == nil {
		return nil, toolspkg.NewToolError(
			toolspkg.ErrorCodeUnavailable,
			id,
			"terminal session service is unavailable",
			toolspkg.ErrToolUnavailable,
			toolspkg.ReasonBackendUnhealthy,
		)
	}
	info, err := n.deps.Sessions.Status(ctx, sessionID)
	if err != nil {
		if errors.Is(err, sessionpkg.ErrSessionNotFound) {
			return nil, terminalSessionDeniedError(id, "terminal session is unavailable")
		}
		return nil, err
	}
	if info == nil {
		return nil, terminalSessionDeniedError(id, "terminal session is unavailable")
	}

	return info, nil
}

func validateTerminalRun(
	active *sessionpkg.PromptRunIdentity,
	req *toolspkg.CallRequest,
	workspaceID, profileID string,
	generation int64,
	held bool,
) error {
	if workspaceID == "" && active.WorkspaceID != "" {
		return &terminalpkg.Error{
			Code:    terminalpkg.ErrorCodeRequiresWorkspace,
			Message: "terminal actions require a workspace",
			Err:     terminalpkg.ErrRequiresWorkspace,
		}
	}
	if active.WorkspaceID != workspaceID || active.ProfileID != profileID || active.SessionID != req.SessionID {
		return terminalSessionDeniedError(
			req.ToolID,
			"terminal action does not match the active session scope",
		)
	}
	if active.RunID != req.RunID {
		return terminalSessionDeniedError(
			req.ToolID,
			"terminal action belongs to a different prompt run",
		)
	}
	if active.Generation != req.Generation || !held && generation != req.Generation {
		return &terminalpkg.Error{
			Code:    terminalpkg.ErrorCodeGenerationFenced,
			Message: "terminal agent run identity is stale",
			Err:     terminalpkg.ErrGenerationFenced,
		}
	}

	return nil
}
