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
	ExpectedFamilyRevision string                             `json:"expected_family_revision,omitempty"`
	AgentName              string                             `json:"agent_name,omitempty"`
	Runtime                *contract.SideRuntimeOverrideInput `json:"runtime,omitempty"`
	Attachments            []string                           `json:"attachments,omitempty"`
	Workspace              string                             `json:"workspace,omitempty"`
	SessionID              string                             `json:"session_id"`
	Message                string                             `json:"message,omitempty"`
	Name                   string                             `json:"name,omitempty"`
	IdempotencyKey         string                             `json:"idempotency_key,omitempty"`
	IncludeArchived        bool                               `json:"include_archived,omitempty"`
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
		session.WithToolActor(ctx, scope),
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
	if !result.Replayed {
		n.deps.actionAuthors.recordSide(ctx, result.ChildSessionID)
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

func (n *daemonNativeTools) sideAttachmentInputs(
	ctx context.Context,
	roots, values []string,
) ([]session.SideAttachmentInput, error) {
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
	if _, err := n.nativeReparentTarget(
		ctx,
		scope,
		req.ToolID,
		workspaceID,
		strings.TrimSpace(input.SessionID),
	); err != nil {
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
	return structuredResult(core.ProjectSideItems(sides), "Side chats")
}

func (n *daemonNativeTools) sessionSideMutation(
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
	workspace, err := nativeResolvedRegistryWorkspaceID(&resolved)
	if err != nil {
		return toolspkg.ToolResult{}, nativeInputError(req.ToolID, err)
	}
	target, err := n.nativeReparentTarget(ctx, scope, req.ToolID, workspace, strings.TrimSpace(input.SessionID))
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	manager, ok := n.deps.Sessions.(core.SessionSideLifecycle)
	if !ok {
		return toolspkg.ToolResult{}, session.ErrSideUnavailable
	}
	if !scope.HumanOperator() {
		if scope.SenderKey() == "" {
			return toolspkg.ToolResult{}, toolspkg.NewWorkspaceAccessDeniedError(
				req.ToolID,
				"A caller session is required.",
			)
		}
		ctx = session.WithToolActor(ctx, scope)
	}
	if req.ToolID == toolspkg.ToolIDSessionSidePromote {
		result, err := manager.PromoteSide(ctx, workspace, target.ProfileID, target.ID)
		if err != nil {
			return toolspkg.ToolResult{}, nativeSideMutationError(req.ToolID, err)
		}
		return structuredResult(
			core.PromotedSidePayload(result, n.deps.Config.Session.Spawn.MaxChildren),
			"Promoted side chat "+target.ID,
		)
	}
	if target.ID == scope.SenderKey() {
		return toolspkg.ToolResult{}, nativeInputError(req.ToolID, errors.New("you cannot delete your own session"))
	}
	if target.Lineage == nil || target.Lineage.Kind != store.LineageKindSide {
		return toolspkg.ToolResult{}, nativeSideMutationError(req.ToolID, session.ErrNotSide)
	}
	revision := strings.TrimSpace(input.ExpectedFamilyRevision)
	if revision == "" {
		return toolspkg.ToolResult{}, nativeInputError(
			req.ToolID,
			errors.New("supply expected_family_revision from session_side_list"),
		)
	}
	result, err := manager.DeleteSideFamily(
		ctx,
		workspace,
		target.ProfileID,
		target.Lineage.ParentSessionID,
		target.ID,
		revision,
	)
	if err != nil {
		return toolspkg.ToolResult{}, nativeSideMutationError(req.ToolID, err)
	}
	n.deps.actionAuthors.forgetSide(target.ID)
	return structuredResult(core.DeletedSidePayload(result), "Deleted side chat "+target.ID)
}

func nativeSideMutationError(id toolspkg.ToolID, err error) error {
	if partial, ok := errors.AsType[*session.SideDeletePartialError](err); ok {
		payload := contract.DeleteSideFamilyPartialErrorPayload{
			Code: "session_delete_partial", Message: partial.Error(), Phase: partial.Phase,
			DeletedIDs: partial.DeletedIDs, FailedID: partial.FailedID,
		}
		refusal := toolspkg.NewToolError(toolspkg.ErrorCode(payload.Code), id, payload.Message, err)
		refusal.PublicMessage, refusal.HTTPStatus = payload.Message, core.StatusForSessionError(partial)
		details, encodeErr := structuredResult(payload, payload.Message)
		if encodeErr != nil {
			return errors.Join(refusal, encodeErr)
		}
		return refusal.WithPartialResult(details)
	}
	code := core.DeriveErrorCode(err)
	message := session.SideErrorMessage(err)
	if errors.Is(err, session.ErrNotSide) && id == toolspkg.ToolIDSessionSideDelete {
		message = "This side chat was already promoted or is not a side chat."
	}
	if errors.Is(err, session.ErrSessionArchived) {
		code, message = "session_archived", "Reopen this side chat before promoting it."
	}
	if reparent := core.SessionReparentErrorCode(err); reparent != "" {
		code, message = reparent, err.Error()
	}
	if code == "" {
		return nativeHTTPStatusToolError(id, err, core.StatusForSessionError(err))
	}
	if message == "" {
		message = "The side chat operation failed."
	}
	refusal := toolspkg.NewToolError(toolspkg.ErrorCode(code), id, message, err)
	refusal.PublicMessage, refusal.HTTPStatus = message, core.StatusForSessionError(err)
	return refusal
}
