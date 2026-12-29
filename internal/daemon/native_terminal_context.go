package daemon

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/credential"
	profilepkg "github.com/compozy/compozy/internal/profile"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func (n *daemonNativeTools) nativeTerminalContext(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
	target nativeTerminalTarget,
) (terminalpkg.Manager, terminalpkg.Actor, string, error) {
	if n == nil || n.deps == nil || n.deps.Terminals == nil {
		return nil, terminalpkg.Actor{}, "", fmt.Errorf(
			"terminal service is unavailable: %w", terminalpkg.ErrServiceUnavailable,
		)
	}
	manager := n.deps.Terminals()
	if manager == nil {
		return nil, terminalpkg.Actor{}, "", fmt.Errorf(
			"terminal service is unavailable: %w", terminalpkg.ErrServiceUnavailable,
		)
	}
	sourceID := strings.TrimSpace(scope.WorkspaceID)
	profileID := strings.TrimSpace(scope.ProfileID)
	if profileID == "" {
		return nil, terminalpkg.Actor{}, "", toolspkg.NewToolError(
			toolspkg.ErrorCodeInvalidInput,
			req.ToolID,
			"terminal profile scope is required",
			toolspkg.ErrToolInvalidInput,
			toolspkg.ReasonSchemaInvalid,
		)
	}
	actor, err := n.terminalCaller(ctx, scope, req)
	if err != nil {
		return nil, terminalpkg.Actor{}, "", err
	}
	destination, err := n.terminalDestination(ctx, manager, scope, req, target)
	if err != nil {
		return nil, terminalpkg.Actor{}, "", err
	}
	workspaceID, profileID := destination.WorkspaceID, destination.ProfileID
	if workspaceID == "" {
		return nil, terminalpkg.Actor{}, "", &terminalpkg.Error{
			Code:    terminalpkg.ErrorCodeRequiresWorkspace,
			Message: "terminal actions require a workspace",
			Err:     terminalpkg.ErrRequiresWorkspace,
		}
	}
	if scope.RemoteCaller == nil && (sourceID != workspaceID || actor.ProfileID != profileID) {
		actor.Source = &terminalpkg.ActorSource{WorkspaceID: sourceID, ProfileID: actor.ProfileID}
		actor.ProfileID = profileID
	}
	return manager, actor, workspaceID, nil
}

func (n *daemonNativeTools) terminalToolInfos(
	ctx context.Context,
	items []terminalpkg.Info,
) ([]terminalToolInfo, error) {
	projected := make([]terminalToolInfo, 0, len(items))
	profileNames := make(map[string]string)
	for _, item := range items {
		profileName, resolved := profileNames[item.ProfileID]
		if !resolved && n.deps.Profiles != nil {
			name, err := n.deps.Profiles.ProfileName(ctx, item.ProfileID)
			if err != nil {
				return nil, err
			}
			profileName = name
			profileNames[item.ProfileID] = name
		}
		projected = append(projected, contract.TerminalInfoPayloadFromDomain(item, profileName))
	}
	return projected, nil
}

func terminalToolError(id toolspkg.ToolID, err error) error {
	if typed, ok := errors.AsType[*credential.Error](err); ok {
		message := terminalpkg.CredentialMessage(typed)
		result := toolspkg.NewToolError(
			toolspkg.ErrorCode(typed.Code),
			id,
			message,
			typed,
			toolspkg.ReasonCode(typed.Code),
		)
		result.PublicMessage = message
		result.HTTPStatus = typed.Status
		return result
	}
	if toolErr, ok := errors.AsType[*toolspkg.ToolError](err); ok {
		return toolErr
	}
	if profileErr, ok := errors.AsType[*profilepkg.Error](err); ok {
		var code terminalpkg.ErrorCode
		switch {
		case errors.Is(profileErr, profilepkg.ErrArchived):
			code = terminalpkg.ErrorCodeProfileArchived
		case errors.Is(profileErr, profilepkg.ErrUnavailable):
			code = terminalpkg.ErrorCodeProfileUnavailable
		case errors.Is(profileErr, profilepkg.ErrSessionConflict):
			code = terminalpkg.ErrorCodeProfileSessionConflict
		}
		if code != "" {
			return terminalCodeToolError(id, code, profileErr.Message, &terminalpkg.Error{
				Code: code, Message: profileErr.Message, Action: profileErr.Action, Err: profileErr,
			})
		}
	}
	terminalErr, ok := errors.AsType[*terminalpkg.Error](err)
	if !ok {
		return nonContractTerminalToolError(id, err)
	}
	if strings.TrimSpace(string(terminalErr.Code)) == "" {
		return nonContractTerminalToolError(id, terminalErr)
	}
	code := contract.TerminalErrorCode(strings.TrimSpace(string(terminalErr.Code)))
	if !contract.IsTerminalErrorCode(code) {
		return nonContractTerminalToolError(id, terminalErr)
	}
	return terminalCodeToolError(id, terminalErr.Code, terminalErr.Error(), err)
}

func terminalSessionDeniedError(id toolspkg.ToolID, message string) error {
	toolErr := toolspkg.NewToolError(
		toolspkg.ErrorCodeDenied,
		id,
		message,
		terminalpkg.ErrRunIdentityIncomplete,
		toolspkg.ReasonSessionDenied,
	)
	toolErr.PublicMessage = message
	return toolErr
}

func terminalCodeToolError(
	id toolspkg.ToolID,
	code terminalpkg.ErrorCode,
	message string,
	err error,
) error {
	if !terminalpkg.IsErrorCode(code) {
		return toolspkg.NewToolError(
			toolspkg.ErrorCodeBackendFailed, id, strings.TrimSpace(message), err,
			toolspkg.ReasonBackendUnhealthy,
		)
	}
	return toolspkg.NewToolError(
		toolspkg.ErrorCode(code),
		id,
		fmt.Sprintf("%s — %s", code, strings.TrimSpace(message)),
		err,
		toolspkg.ReasonCode(code),
	)
}

func nonContractTerminalToolError(id toolspkg.ToolID, err error) error {
	switch {
	case errors.Is(err, terminalpkg.ErrApprovalRequired):
		return toolspkg.NewToolError(
			toolspkg.ErrorCodeApprovalRequired, id, err.Error(), err, toolspkg.ReasonApprovalRequired,
		)
	case errors.Is(err, terminalpkg.ErrPolicyDenied):
		return toolspkg.NewToolError(
			toolspkg.ErrorCodeDenied, id, err.Error(), err, toolspkg.ReasonPolicyDenied,
		)
	case errors.Is(err, terminalpkg.ErrRunIdentityIncomplete):
		return toolspkg.NewToolError(
			toolspkg.ErrorCodeDenied, id, err.Error(), err, toolspkg.ReasonSessionDenied,
		)
	case errors.Is(err, terminalpkg.ErrUnsupported):
		return toolspkg.NewToolError(
			toolspkg.ErrorCodeInvalidInput, id, err.Error(), err, toolspkg.ReasonSchemaInvalid,
		)
	case errors.Is(err, terminalpkg.ErrShuttingDown):
		return toolspkg.NewToolError(
			toolspkg.ErrorCodeUnavailable, id, err.Error(), err, toolspkg.ReasonBackendUnhealthy,
		)
	case errors.Is(err, terminalpkg.ErrServiceUnavailable):
		return toolspkg.NewToolError(
			toolspkg.ErrorCodeUnavailable, id, err.Error(), err, toolspkg.ReasonBackendUnhealthy,
		)
	case errors.Is(err, terminalpkg.ErrInputResolved),
		errors.Is(err, terminalpkg.ErrInputResolving):
		return toolspkg.NewToolError(
			toolspkg.ErrorCodeConflict, id, err.Error(), err,
		)
	default:
		return toolspkg.NewToolError(toolspkg.ErrorCodeBackendFailed, id, err.Error(), err)
	}
}

type nativeTerminalTarget struct {
	workspace string
	id        terminalpkg.ID
}

type terminalDestinationResolver interface {
	TerminalDestination(terminalpkg.ID) (terminalpkg.Destination, bool)
}

// The API binds remote calls. Only local ID calls still need an owner lookup.
func (n *daemonNativeTools) terminalDestination(
	ctx context.Context,
	manager terminalpkg.Manager,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
	target nativeTerminalTarget,
) (terminalpkg.Destination, error) {
	current := terminalpkg.Destination{
		WorkspaceID: strings.TrimSpace(scope.WorkspaceID),
		ProfileID:   strings.TrimSpace(scope.ProfileID),
	}
	if target.id == "" {
		if workspaceID := strings.TrimSpace(target.workspace); workspaceID != "" {
			current.WorkspaceID = workspaceID
		} else if scope.RemoteCaller != nil {
			err := toolspkg.NewToolError(
				toolspkg.ErrorCodeInvalidInput,
				req.ToolID,
				"workspace is required on another computer. List workspaces with compozy__workspace_list on that computer.",
				toolspkg.ErrToolInvalidInput,
				toolspkg.ReasonSchemaInvalid,
			)
			err.PublicMessage = err.Message
			return current, err
		}
		return current, nil
	}
	if scope.RemoteCaller != nil {
		if current.WorkspaceID == "" {
			current.WorkspaceID = workspaceaccess.UserSelector
		}
		return current, nil
	}
	resolver, ok := manager.(terminalDestinationResolver)
	if !ok {
		return current, nil
	}
	owner, found := resolver.TerminalDestination(target.id)
	if !found {
		return current, &terminalpkg.Error{
			Code:    terminalpkg.ErrorCodeNotFound,
			Message: terminalpkg.ErrNotFound.Error(),
			Err:     terminalpkg.ErrNotFound,
		}
	}
	if owner.WorkspaceID == "" {
		owner.WorkspaceID = workspaceaccess.UserSelector
	}
	if owner == current {
		return owner, nil
	}
	binder := newNativeWorkspaceInputBinder(
		n.deps.Workspaces,
		n.deps.Sessions,
		n.deps.WorkspaceAccess,
		n.deps.WorkspaceAccessPrompter,
	)
	actor, _, err := binder.nativeWorkspaceAccessActor(ctx, scope)
	if err != nil {
		return current, errors.Join(nativeWorkspaceAccessDeniedError(req.ToolID), err)
	}
	_, err = binder.authorizeAccessTarget(
		ctx,
		scope,
		terminalToolDescriptor(req.ToolID),
		req,
		actor,
		nativeAccessTarget{
			ref:   workspaceaccess.ScopeTarget(owner.WorkspaceID, owner.ProfileID),
			label: owner.WorkspaceID,
		},
	)
	return owner, err
}
