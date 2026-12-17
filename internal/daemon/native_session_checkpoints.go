package daemon

import (
	"context"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

type nativeCheckpointTarget struct {
	Workspace string `json:"workspace,omitempty"`
	SessionID string `json:"session_id"`
}

type nativeCheckpointRoute struct {
	reader    core.SessionCheckpointReader
	access    session.CheckpointAccess
	sessionID string
}

func (n *daemonNativeTools) checkpointRoute(
	ctx context.Context, scope toolspkg.Scope, id toolspkg.ToolID, target nativeCheckpointTarget,
) (nativeCheckpointRoute, error) {
	if principal, remote := remotehost.PrincipalFromContext(ctx); remote {
		if err := remotehost.CheckScope(principal, remoteproto.ScopeSessions); err != nil {
			return nativeCheckpointRoute{}, asComputerToolError(id, err)
		}
	}
	sessionID, err := requiredNativeString(id, "session_id", target.SessionID)
	if err != nil {
		return nativeCheckpointRoute{}, err
	}
	workspaceID, err := n.nativeWorkspaceID(ctx, id, target.Workspace, scope)
	if err != nil {
		return nativeCheckpointRoute{}, err
	}
	reader, ok := n.deps.Sessions.(core.SessionCheckpointReader)
	if !ok {
		return nativeCheckpointRoute{}, nativeUnavailableError(id, "Session checkpoints are unavailable.")
	}
	owner, err := reader.SessionOwner(ctx, sessionID)
	if err != nil {
		return nativeCheckpointRoute{}, core.CheckpointError(err)
	}
	if owner.SessionID != sessionID || owner.WorkspaceID != workspaceID || scope.AllProfiles ||
		(owner.ProfileID != scope.ProfileID && !toolspkg.SessionTargetAuthorized(ctx, sessionID)) {
		return nativeCheckpointRoute{}, toolspkg.NewWorkspaceAccessDeniedError(id,
			"This operation requires a session in the selected workspace and profile.")
	}
	return nativeCheckpointRoute{
		reader: reader, sessionID: sessionID, access: core.CheckpointAccess(ctx, reader, owner),
	}, nil
}

func (n *daemonNativeTools) sessionCheckpoints(
	ctx context.Context, scope toolspkg.Scope, req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input struct {
		nativeCheckpointTarget
		Query  string `json:"q,omitempty"`
		Cursor string `json:"cursor,omitempty"`
		Limit  int    `json:"limit,omitempty"`
	}
	input.Limit = core.DefaultCheckpointLimit
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	route, err := n.checkpointRoute(ctx, scope, req.ToolID, input.nativeCheckpointTarget)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	result, err := route.reader.ListCheckpoints(ctx, route.sessionID, session.ListCheckpointsOptions{
		Query: input.Query, Cursor: input.Cursor, Limit: input.Limit, Access: route.access,
	})
	if err != nil {
		return toolspkg.ToolResult{}, core.CheckpointError(err)
	}
	return structuredResult(core.SessionCheckpointsPayload(result, route.access), route.sessionID)
}

func (n *daemonNativeTools) sessionRewindPreview(
	ctx context.Context, scope toolspkg.Scope, req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input struct {
		nativeCheckpointTarget
		contract.SessionRewindPreviewRequest
	}
	input.FilesLimit = core.DefaultRewindFileLimit
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	route, err := n.checkpointRoute(ctx, scope, req.ToolID, input.nativeCheckpointTarget)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	if strings.TrimSpace(input.MessageID) == "" {
		return toolspkg.ToolResult{}, nativeRequiredInputError(req.ToolID, nativeSessionMessageIDKey)
	}
	result, err := route.reader.PreviewRewind(ctx, route.sessionID, session.PreviewRewindOptions{
		MessageID: strings.TrimSpace(input.MessageID), FilesLimit: input.FilesLimit,
		FilesCursor: input.FilesCursor, Access: route.access,
	})
	if err != nil {
		return toolspkg.ToolResult{}, core.CheckpointError(err)
	}
	return structuredResult(core.SessionRewindPreviewPayload(result, route.access), result.TargetMessageID)
}

func (n *daemonNativeTools) sessionRewind(
	ctx context.Context, scope toolspkg.Scope, req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input struct {
		nativeCheckpointTarget
		contract.SessionConversationRewindRequest
	}
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	if input.RestoreFiles {
		if err := core.CheckRewindFileWrite(ctx); err != nil {
			return toolspkg.ToolResult{}, err
		}
	}
	route, err := n.checkpointRoute(ctx, scope, req.ToolID, input.nativeCheckpointTarget)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	opts, err := core.RewindOptions(input.SessionConversationRewindRequest)
	if errors.Is(err, session.ErrValidation) {
		return toolspkg.ToolResult{}, nativeInputError(req.ToolID, err)
	}
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	opts.Access = route.access
	result, err := n.deps.Sessions.RewindConversation(ctx, route.sessionID, opts)
	if err != nil {
		return toolspkg.ToolResult{}, core.CheckpointError(err)
	}
	return sessionRewindViews.result(req.View, contract.SessionConversationRewindResponse{
		Session: core.SessionPayloadFromInfo(result.Session.Info()),
		Rewind:  core.SessionRewindPayload(result, route.access),
	})
}
