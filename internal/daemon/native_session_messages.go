package daemon

import (
	"context"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/session"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func (n *daemonNativeTools) sessionMessages(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input struct {
		Workspace string `json:"workspace"`
		Scope     string `json:"scope"`
		Since     string `json:"since"`
		Limit     *int   `json:"limit"`
		Cursor    string `json:"cursor"`
	}
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	reader, ok := n.deps.Sessions.(core.SessionMessageReader)
	if !ok {
		return toolspkg.ToolResult{}, nativeUnavailableError(req.ToolID, "Message receipts are unavailable.")
	}
	profiles, err := n.nativeProfileReadScope(ctx, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	actor := sessionMessageActor(ctx, scope)
	query := core.SessionMessagesQuery{Scope: profiles, Since: input.Since, Limit: input.Limit, Cursor: input.Cursor,
		AllWorkspaces: input.Scope == "all" || (scope.Operator && input.Workspace == "" && scope.WorkspaceID == "")}
	if query.AllWorkspaces {
		if input.Workspace != "" {
			return toolspkg.ToolResult{}, nativeInputError(
				req.ToolID,
				errors.New("workspace and scope=all cannot be combined"),
			)
		}
		if !actor.Operator {
			if n.deps.WorkspaceAccess == nil {
				return toolspkg.ToolResult{}, nativeWorkspaceAccessDeniedError(req.ToolID)
			}
			decision, accessErr := n.deps.WorkspaceAccess.Authorize(
				ctx,
				workspaceaccess.Request{
					Actor:    actor,
					ReadOnly: true,
					Seam:     workspaceaccess.SeamCatalog,
					Target: workspaceaccess.TargetRef{
						Kind:        workspaceaccess.TargetAggregate,
						Surface:     "session catalog",
						ProfileID:   profiles.ProfileID,
						AllProfiles: profiles.AllProfiles,
					},
				},
			)
			if accessErr != nil || !decision.Allowed {
				return toolspkg.ToolResult{}, nativeWorkspaceAccessDeniedError(req.ToolID)
			}
		}
	} else {
		query.Workspace, err = n.sessionListWorkspaceID(ctx, input.Workspace, scope)
		if err != nil {
			return toolspkg.ToolResult{}, err
		}
	}
	viewer := core.SessionMessageViewer{Actor: actor, Policy: n.deps.WorkspaceAccess}
	result, err := core.SessionMessages(ctx, reader, viewer, query, time.Now().UTC())
	if errors.Is(err, session.ErrListQueryInvalid) {
		return toolspkg.ToolResult{}, nativeInputError(req.ToolID, err)
	}
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	return structuredResult(result, "Session messages")
}

func sessionMessageActor(ctx context.Context, scope toolspkg.Scope) workspaceaccess.ActorRef {
	// The device can have operator access when an agent made the call.
	origin := workspaceaccess.OriginFromContext(ctx)
	actor := workspaceaccess.ActorRef{
		Kind:        origin.Kind,
		Operator:    scope.Operator,
		SessionID:   scope.SessionID,
		WorkspaceID: scope.WorkspaceID,
		AgentName:   scope.AgentName,
	}
	if scope.AgentShell {
		actor.Kind = workspaceaccess.ActorAgentSession
		actor.Operator = false
		actor.SessionID = scope.ShellSessionID
	}
	return actor
}
