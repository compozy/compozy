package components

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/transcriptblock"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

const componentApprovalCommand = "transcript-component"

type componentApprovalTarget struct {
	SessionID   string `json:"session_id"`
	BlockID     string `json:"block_id"`
	ActionID    string `json:"action_id"`
	ViewSession string `json:"view_session,omitempty"`
	Revision    string `json:"revision,omitempty"`
	InputDigest string `json:"input_digest"`
}

func IsComponentApproval(status *tools.ApprovalStatus) bool {
	return status.Target.Kind == tools.ApprovalTargetTool && status.CommandID == componentApprovalCommand
}

func componentToolID(owner, name string) (tools.ToolID, error) {
	if !strings.Contains(name, "__") {
		id, err := tools.CanonicalToolID("ext", owner, name)
		if err == nil {
			return id, nil
		}
		return "", ErrActionForbidden
	}
	namespace, err := tools.CanonicalToolID("ext", owner)
	id := tools.ToolID(name)
	if err != nil || id.Validate() != nil || !strings.HasPrefix(name, namespace.String()+"__") {
		return "", ErrActionForbidden
	}
	return id, nil
}

func checkComponentTool(
	ctx context.Context, registry tools.Registry, scope tools.Scope, owner string, action transcriptblock.Action,
) error {
	if registry == nil {
		return ErrActionForbidden
	}
	id, err := componentToolID(owner, action.Tool)
	if err != nil {
		return err
	}
	view, err := registry.Get(ctx, scope, id)
	if err != nil {
		return normalizeActionToolError(err)
	}
	if !view.Decision.Callable || view.Descriptor.Source.Kind != tools.SourceExtension ||
		view.Descriptor.Source.Owner != owner || view.Descriptor.Backend.Kind != tools.BackendExtensionHost ||
		view.Descriptor.Backend.ExtensionID != owner {
		return ErrActionForbidden
	}
	return nil
}

func beginComponentToolAction(
	ctx context.Context, deps ActionDependencies, info *session.Info, ref ActionReference,
	owner string, action transcriptblock.Action,
) (ActionResult, error) {
	if deps.Tools == nil {
		return ActionResult{}, ErrActionForbidden
	}
	scope := componentToolScope(info)
	invocation, err := store.NewID("ca")
	if err != nil {
		return ActionResult{}, err
	}
	toolID := tools.ToolID(action.Tool)
	input := componentToolInput(action)
	err = callComponentTool(ctx, deps.Tools, scope, toolID, input, invocation, owner, "")
	if err == nil {
		return ActionResult{Kind: action.Kind}, nil
	}
	toolErr, ok := errors.AsType[*tools.ToolError](err)
	if !ok || !slices.Contains(toolErr.ReasonCodes, tools.ReasonApprovalTokenMissing) {
		return ActionResult{}, normalizeActionToolError(err)
	}
	if deps.Approvals == nil || deps.Now == nil {
		return ActionResult{}, errors.New("component tool approval runtime unavailable")
	}
	digest, err := tools.ApprovalInputDigest(input, "")
	if err != nil {
		return ActionResult{}, err
	}
	payload, err := jsonv2.Marshal(componentApprovalTarget{
		SessionID: info.ID, BlockID: ref.BlockID, ActionID: ref.ActionID,
		ViewSession: ref.ViewSession, Revision: ref.Revision, InputDigest: digest,
	})
	if err != nil {
		return ActionResult{}, err
	}
	ticket, err := deps.Approvals.Begin(ctx, tools.ApprovalRequest{
		ProfileID: scope.ProfileID, WorkspaceID: cmp.Or(scope.WorkspaceID, workspaceaccess.UserSelector),
		InvocationID: invocation, CommandID: componentApprovalCommand,
		Origin: tools.ApprovalOriginComponent,
		Target: tools.ApprovalTarget{Kind: tools.ApprovalTargetTool, ToolID: toolID, Payload: payload},
		Args:   json.RawMessage(`{}`), ExpiresAt: deps.Now().UTC().Add(deps.ApprovalTTL),
	})
	if err != nil {
		return ActionResult{}, err
	}
	return ActionResult{Kind: action.Kind, ApprovalID: ticket.ApprovalID}, nil
}

func (s *Service) DispatchApproval(ctx context.Context, status *tools.ApprovalStatus) (json.RawMessage, error) {
	deps := s.actionDependencies()
	if !IsComponentApproval(status) || deps.Sessions == nil || deps.Tokens == nil || deps.Tools == nil {
		return nil, ErrActionForbidden
	}
	var target componentApprovalTarget
	if err := jsonv2.Unmarshal(status.Target.Payload, &target); err != nil {
		return nil, err
	}
	info, err := deps.Sessions.Status(ctx, target.SessionID)
	if err != nil {
		return nil, err
	}
	if info == nil || cmp.Or(info.ProfileID, store.DefaultProfileID) != status.ProfileID ||
		cmp.Or(info.WorkspaceID, workspaceaccess.UserSelector) != status.WorkspaceID {
		return nil, ErrActionForbidden
	}
	snapshot, action, err := s.resolveAction(ctx, info.ID, ActionReference{
		BlockID: target.BlockID, ActionID: target.ActionID, ViewSession: target.ViewSession, Revision: target.Revision,
	})
	if err != nil {
		return nil, err
	}
	if action.Kind != transcriptblock.ActionTool || tools.ToolID(action.Tool) != status.Target.ToolID {
		return nil, ErrActionForbidden
	}
	owner := snapshot.record.Extension
	if err := s.checkAction(ctx, info, owner, action); err != nil {
		return nil, err
	}
	scope := componentToolScope(info)
	input := componentToolInput(action)
	if _, err := tools.ApprovalInputDigest(input, target.InputDigest); err != nil {
		return nil, ErrActionStale
	}
	grant, err := deps.Tokens.CreateToolApproval(ctx, scope, tools.ApprovalTokenRequest{
		ToolID: status.Target.ToolID, SessionID: info.ID, WorkspaceID: scope.WorkspaceID, Input: input,
	})
	if err != nil {
		return nil, normalizeActionToolError(err)
	}
	err = normalizeActionToolError(callComponentTool(
		ctx, deps.Tools, scope, status.Target.ToolID, input, status.InvocationID, owner, grant.ApprovalToken,
	))
	s.recordAction(ctx, info, snapshot.record, action, ActionResult{}, err)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(`{"status":"completed"}`), nil
}

func componentToolInput(action transcriptblock.Action) json.RawMessage {
	if len(action.Input) == 0 {
		return json.RawMessage(`{}`)
	}
	return action.Input
}

func callComponentTool(
	ctx context.Context, registry tools.Registry, scope tools.Scope, toolID tools.ToolID,
	input json.RawMessage, invocation, owner, token string,
) error {
	result, err := registry.Call(ctx, scope, tools.CallRequest{
		ToolID: toolID, ToolCallID: invocation, CorrelationID: invocation, Input: input,
		ExpectedExtension: owner, ApprovalToken: token,
	})
	if err == nil && bytes.Equal(result.Metadata["is_error"], []byte("true")) {
		return errors.New("component tool reported a failure")
	}
	return err
}

func normalizeActionToolError(err error) error {
	switch {
	case errors.Is(err, tools.ErrToolInvalidInput):
		return ErrActionInvalidInput
	case errors.Is(err, tools.ErrToolDenied), errors.Is(err, tools.ErrToolNotFound),
		errors.Is(err, tools.ErrToolUnavailable), errors.Is(err, tools.ErrToolApprovalRequired):
		return ErrActionForbidden
	default:
		return err
	}
}
