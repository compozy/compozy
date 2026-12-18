package daemon

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/attachments"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

type sessionSideInput struct {
	AgentName       string                             `json:"agent_name,omitempty"`
	Runtime         *contract.SideRuntimeOverrideInput `json:"runtime,omitempty"`
	Attachments     []string                           `json:"attachments,omitempty"`
	Workspace       string                             `json:"workspace,omitempty"`
	SessionID       string                             `json:"session_id"`
	Message         string                             `json:"message,omitempty"`
	Name            string                             `json:"name,omitempty"`
	IdempotencyKey  string                             `json:"idempotency_key,omitempty"`
	IncludeArchived bool                               `json:"include_archived,omitempty"`
}

func (n *daemonNativeTools) sessionSideOpen(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input sessionSideInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	resolved, err := n.nativeResolvedWorkspace(ctx, req.ToolID, input.Workspace, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	workspaceID, err := nativeResolvedRegistryWorkspaceID(&resolved)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	manager, ok := n.deps.Sessions.(core.SessionSideManager)
	if !ok {
		return toolspkg.ToolResult{}, errors.New("daemon: side chats are unavailable")
	}
	reader, ok := n.deps.Sessions.(interface {
		SessionOwner(context.Context, string) (store.SessionOwner, error)
	})
	if !ok {
		return toolspkg.ToolResult{}, errors.New("daemon: side source owner reader is unavailable")
	}
	owner, err := reader.SessionOwner(ctx, strings.TrimSpace(input.SessionID))
	if err != nil {
		return toolspkg.ToolResult{}, nativeDeriveToolError(req.ToolID, err)
	}
	if owner.WorkspaceID != workspaceID || (scope.ProfileID != "" && owner.ProfileID != scope.ProfileID) {
		return toolspkg.ToolResult{}, nativeDeriveToolError(req.ToolID, session.ErrSessionNotFound)
	}
	files, err := n.sideAttachmentInputs(ctx, nativeWorkspaceAttachmentRoots(&resolved), input.Attachments)
	if err != nil {
		return toolspkg.ToolResult{}, nativeInputError(req.ToolID, err)
	}
	result, err := manager.OpenSide(
		ctx,
		session.OpenSideOpts{
			SourceSessionID: strings.TrimSpace(input.SessionID),
			WorkspaceID:     workspaceID,
			ProfileID:       owner.ProfileID,
			Message:         input.Message,
			AgentName:       input.AgentName,
			Runtime:         input.Runtime.SessionRuntime(),
			Attachments:     files,
			Name:            input.Name,
			IdempotencyKey:  input.IdempotencyKey,
		},
	)
	if err != nil {
		return toolspkg.ToolResult{}, nativeDeriveToolError(req.ToolID, core.DeriveFailure(err, result))
	}
	return structuredResult(struct {
		SideSessionID        string `json:"side_session_id"`
		SourceSessionID      string `json:"source_session_id"`
		Seed                 string `json:"seed"`
		SourceTurnInProgress bool   `json:"source_turn_in_progress"`
		Replayed             bool   `json:"replayed"`
	}{
		SideSessionID: result.ChildSessionID, SourceSessionID: result.SourceSessionID, Seed: string(result.Seed),
		SourceTurnInProgress: result.SourceTurnInProgress, Replayed: result.Replayed,
	}, "Opened side chat "+result.ChildSessionID)
}

func (n *daemonNativeTools) sideAttachmentInputs(ctx context.Context, roots, values []string) ([]session.SideAttachmentInput, error) {
	if len(values) == 0 {
		return nil, nil
	}
	limits := n.deps.Config.Session.Attachments
	if len(values) > limits.MaxFilesPerPrompt {
		return nil, fmt.Errorf("attachments exceed max_files_per_prompt %d", limits.MaxFilesPerPrompt)
	}
	files := make([]session.SideAttachmentInput, 0, len(values))
	for _, raw := range values {
		value := strings.TrimSpace(raw)
		if id, err := attachments.ParseAttachmentID(value); err == nil {
			files = append(files, session.SideAttachmentInput{SourceAttachmentID: id})
			continue
		}
		name, data, err := readNativeAttachmentPath(ctx, roots, value, limits.MaxFileBytes)
		if err != nil {
			return nil, err
		}
		files = append(files, session.SideAttachmentInput{LocalFilePath: value, Bytes: data, DisplayName: name})
	}
	return files, nil
}

func (n *daemonNativeTools) sessionSideList(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input sessionSideInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	_, workspaceID, err := n.nativeDeriveTarget(ctx, scope, req.ToolID, input.Workspace)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	manager, ok := n.deps.Sessions.(core.SessionSideManager)
	if !ok {
		return toolspkg.ToolResult{}, errors.New("daemon: side chats are unavailable")
	}
	sides, err := manager.ListSides(ctx, workspaceID, strings.TrimSpace(input.SessionID), input.IncludeArchived)
	if err != nil {
		return toolspkg.ToolResult{}, nativeDeriveToolError(req.ToolID, err)
	}
	return structuredResult(core.SessionSidesPayload(sides), "Side chats")
}
