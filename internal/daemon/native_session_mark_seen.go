package daemon

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/compozy/compozy/internal/api/contract"
	core "github.com/compozy/compozy/internal/api/core"
	"github.com/compozy/compozy/internal/session"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

type scopedSessionInput struct {
	Workspace string `json:"workspace,omitempty"`
	SessionID string `json:"session_id"`
}

func (n *daemonNativeTools) sessionMarkSeen(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input struct {
		scopedSessionInput
		AcknowledgeBlockers bool `json:"acknowledge_blockers,omitempty"`
	}
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	resolved, err := n.nativeResolvedWorkspace(ctx, req.ToolID, input.Workspace, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	workspaceID, err := nativeResolvedRegistryWorkspaceID(&resolved)
	if err != nil {
		return toolspkg.ToolResult{}, nativeInputError(req.ToolID, err)
	}
	if _, err := n.nativeSessionInWorkspace(ctx, scope, req.ToolID, workspaceID, input.SessionID); err != nil {
		return toolspkg.ToolResult{}, err
	}
	manager, ok := n.deps.Sessions.(core.SessionAttentionSeenManager)
	if !ok {
		return toolspkg.ToolResult{}, errors.New("daemon: session attention manager is required")
	}
	info, err := core.MarkSessionOccurrence(
		context.WithoutCancel(ctx),
		manager,
		n.seenInstances(scope),
		input.SessionID,
		session.AttentionSeenOptions{AcknowledgeBlockers: input.AcknowledgeBlockers},
	)
	if errors.Is(err, session.ErrAttentionRequiresAction) {
		return toolspkg.ToolResult{}, toolspkg.NewToolError(
			toolspkg.ErrorCodeAttentionRequiresAction, req.ToolID, err.Error(), err,
		)
	}
	if errors.Is(err, session.ErrAttentionChanged) {
		return toolspkg.ToolResult{}, toolspkg.NewToolError(toolspkg.ErrorCodeConflict, req.ToolID, err.Error(), err)
	}
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	payload := core.SessionPayloadFromInfo(info, n.deps.Config.Session.Spawn.MaxChildren)
	return sessionRecordViews.result(req.View, payload)
}

func (n *daemonNativeTools) seenInstances(scope toolspkg.Scope) *core.AgentInstanceAPI {
	if nativeWorkspaceScopeHasOperatorAuthority(scope) && n.deps.AgentInstances != nil {
		return n.deps.AgentInstances()
	}
	return nil
}

// sessionMarkSeenBatchInput names the workspace as every native tool does. The dispatcher
// fills it with the caller's workspace, so the other selectors take precedence over it.
type sessionMarkSeenBatchInput struct {
	Workspace           string   `json:"workspace,omitempty"`
	SessionIDs          []string `json:"session_ids,omitempty"`
	RootSessionID       string   `json:"root_session_id,omitempty"`
	AllWorkspaces       bool     `json:"all_workspaces,omitempty"`
	AcknowledgeBlockers bool     `json:"acknowledge_blockers,omitempty"`
	DryRun              bool     `json:"dry_run,omitempty"`
}

func (i *sessionMarkSeenBatchInput) request() contract.SessionMarkSeenBatchRequest {
	request := contract.SessionMarkSeenBatchRequest{
		SessionIDs: i.SessionIDs, RootSessionID: i.RootSessionID, AllWorkspaces: i.AllWorkspaces,
		AcknowledgeBlockers: i.AcknowledgeBlockers, DryRun: i.DryRun,
	}
	if i.SessionIDs == nil && i.RootSessionID == "" && !i.AllWorkspaces {
		request.WorkspaceID = i.Workspace
	}
	return request
}

// Authorize each requested owner before the first write. Descendants must have the root's owner.
func (b *nativeWorkspaceInputBinder) authorizeSeenBatch(
	ctx context.Context,
	scope toolspkg.Scope,
	d toolspkg.Descriptor,
	call toolspkg.CallRequest,
) error {
	var input sessionMarkSeenBatchInput
	if err := json.Unmarshal(call.Input, &input); err != nil {
		return nativeInputError(d.ID, err)
	}
	body := input.request()
	if err := core.ValidateMarkSeenScope(&body); err != nil {
		return nativeInputError(d.ID, err)
	}
	actor, profile, err := b.nativeWorkspaceAccessActor(ctx, scope)
	if err != nil {
		return errors.Join(nativeWorkspaceAccessDeniedError(d.ID), err)
	}
	if body.WorkspaceID != "" {
		return b.authorizeWorkspaceTarget(ctx, scope, d, call, actor, body.WorkspaceID)
	}
	ids := body.SessionIDs
	if body.RootSessionID != "" {
		ids = []string{body.RootSessionID}
	}
	for _, id := range ids {
		if _, err := b.authorizeNativeSessionTarget(
			ctx,
			scope,
			d,
			call,
			nativeSessionTargetRequest{actor: actor, actorProfileID: profile, sessionID: id},
		); err != nil {
			return err
		}
	}
	return nil
}

func (n *daemonNativeTools) sessionMarkSeenBatch(
	ctx context.Context,
	scope toolspkg.Scope,
	req toolspkg.CallRequest,
) (toolspkg.ToolResult, error) {
	var input sessionMarkSeenBatchInput
	if err := decodeNativeInput(req, &input); err != nil {
		return toolspkg.ToolResult{}, err
	}
	body := input.request()
	if body.WorkspaceID != "" {
		workspaceID, err := n.archiveStoppedWorkspaceID(ctx, body.WorkspaceID)
		if err != nil {
			return toolspkg.ToolResult{}, nativeInputError(req.ToolID, err)
		}
		body.WorkspaceID = workspaceID
	}
	if err := core.ValidateMarkSeenScope(&body); err != nil {
		return toolspkg.ToolResult{}, nativeInputError(req.ToolID, err)
	}
	manager, ok := n.deps.Sessions.(core.SessionBatchSeenManager)
	if !ok {
		return toolspkg.ToolResult{}, session.ErrAttentionSeenUnavailable
	}
	profile, _, _, err := n.nativeCurrentProfileIdentity(ctx, scope)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	if body.AllWorkspaces {
		allowed, err := n.sessionCleanupReachesAllWorkspaces(ctx, scope)
		if err != nil {
			return toolspkg.ToolResult{}, err
		}
		if !allowed {
			return toolspkg.ToolResult{}, nativeWorkspaceAccessDeniedError(req.ToolID)
		}
		toolspkg.MarkOutsideCallerScope(ctx)
	}
	report, err := core.MarkSessionBatch(ctx, manager, n.seenInstances(scope), profile, body)
	if err != nil {
		return toolspkg.ToolResult{}, err
	}
	return structuredResult(report, "Session attention summary")
}
