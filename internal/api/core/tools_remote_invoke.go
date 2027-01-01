package core

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/terminal"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/gin-gonic/gin"
)

const remoteResourceNotFoundCode = "not_found"

type callerVerifier interface {
	VerifyCaller(context.Context, remotehost.Principal, remotehost.CallerRequest) (remotehost.VerifiedCaller, error)
}

func (h *BaseHandlers) AgentReach(c *gin.Context) {
	p, ok := remotehost.PrincipalFromContext(c.Request.Context())
	host, ready := h.Remote.(interface{ AgentReach() remoteproto.AgentReach })
	if !ok || p.DeviceID == "" {
		RespondRemoteError(c, remotehost.ErrCallerInvalid)
		return
	}
	if !ready {
		RespondRemoteError(c, remotehost.ErrCallerUnavailable)
		return
	}
	c.JSON(http.StatusOK, host.AgentReach())
}

// Raw values preserve the digest and distinguish an absent selector from an explicit null.
type invokeEnvelope struct {
	contract.ToolInvokeRequest
	RemoteCaller  json.RawMessage `json:"remote_caller"`
	ComputerProof json.RawMessage `json:"computer_proof"`
	SessionID     json.RawMessage `json:"session_id"`
	AgentName     json.RawMessage `json:"agent_name"`
	TurnID        json.RawMessage `json:"turn_id"`
	ApprovalToken json.RawMessage `json:"approval_token"`
	WorkspaceID   json.RawMessage `json:"workspace_id"`
	Workspace     json.RawMessage `json:"workspace"`
	Profile       json.RawMessage `json:"profile"`
}

func (h *BaseHandlers) bindToolInvoke(
	c *gin.Context,
	id toolspkg.ToolID,
) (contract.ToolInvokeRequest, *toolspkg.RemoteCaller, bool) {
	var e invokeEnvelope
	if err := c.ShouldBindJSON(&e); err != nil {
		h.respondToolInvokeDecodeError(c, id, err)
		return contract.ToolInvokeRequest{}, nil, false
	}
	ctx := c.Request.Context()
	p, remote := remotehost.PrincipalFromContext(ctx)
	req := e.ToolInvokeRequest
	reject := func(err error) (contract.ToolInvokeRequest, *toolspkg.RemoteCaller, bool) {
		if h.Logger != nil {
			h.Logger.WarnContext(
				ctx,
				"remote.caller.rejected",
				"device",
				p.DeviceID,
				"reason",
				remotehost.DescribeError(err).Code,
			)
		}
		RespondRemoteError(c, err)
		return contract.ToolInvokeRequest{}, nil, false
	}
	override, outer := e.overrides(c.Request.URL.Query())
	if remote && override {
		return reject(remotehost.ErrRemoteCallerOverride)
	}
	if e.RemoteCaller == nil && e.ComputerProof == nil {
		if err := e.decodeLocalFields(&req); err != nil {
			h.respondToolInvokeDecodeError(c, id, err)
			return contract.ToolInvokeRequest{}, nil, false
		}
		if remote && !bindNativePlacement(c, id, &req) {
			return req, nil, false
		}
		return req, nil, true
	}
	if !remote || e.RemoteCaller == nil {
		return reject(remotehost.ErrCallerInvalid)
	}
	if outer {
		return reject(remotehost.ErrRemoteCallerOverride)
	}
	verifier, ok := h.Remote.(callerVerifier)
	if !ok {
		return reject(remotehost.ErrCallerUnavailable)
	}
	var proof string
	if e.ComputerProof != nil && (json.Unmarshal(e.ComputerProof, &proof) != nil || proof == "") {
		return reject(remotehost.ErrCallerInvalid)
	}
	verified, err := verifier.VerifyCaller(
		ctx,
		p,
		remotehost.CallerRequest{
			ToolID:              id.String(),
			RemoteCaller:        e.RemoteCaller,
			Input:               req.Input,
			ComputerProof:       proof,
			HasOuterDestination: outer,
		},
	)
	if err != nil {
		return reject(err)
	}
	caller := remoteCallerFromVerified(&verified)
	req.ToolCallID, req.TurnID = caller.ToolCallID, caller.TurnID
	ok = bindNativePlacement(c, id, &req)
	return req, caller, ok
}

func (h *BaseHandlers) bindAgentDestination(
	c *gin.Context,
	scope *toolspkg.Scope,
	call toolspkg.CallRequest,
	caller *toolspkg.RemoteCaller,
) bool {
	scope.RemoteCaller, scope.ActorKind = caller, string(workspaceaccess.ActorRemoteAgent)
	scope.WorkspaceID, scope.ProfileID = "", store.DefaultProfileID
	scope.AgentShell = false
	if caller.Ceiling.Level == "deny-all" && caller.Ceiling.WorkspaceAccess != "unrestricted" {
		if _, _, reply := session.RemoteReplyAddress(
			call.Input,
		); call.ToolID != toolspkg.ToolIDSessionPrompt ||
			!reply {
			h.respondToolError(c, toolspkg.NewToolError(toolspkg.ErrorCodeForwardDenied, call.ToolID,
				"The caller cannot use another computer.", toolspkg.ErrToolDenied, toolspkg.ReasonPolicyDenied))
			return false
		}
	}
	var input agentDestinationInput
	if err := json.Unmarshal(call.Input, &input); err != nil {
		h.respondToolInvokeDecodeError(c, call.ToolID, err)
		return false
	}
	if err := toolspkg.RequireRemoteTerminalWorkspace(call.ToolID, call.Input); err != nil {
		h.respondToolError(c, err)
		return false
	}
	if !h.bindAgentProfile(c, scope, strings.TrimSpace(input.Profile)) {
		return false
	}
	destination, ok := h.agentDestination(c.Request.Context(), scope, call.ToolID, &input)
	if !ok {
		abortMissingAgentDestination(c)
		return false
	}
	scope.WorkspaceID, scope.ProfileID = destination.WorkspaceID, destination.ProfileID
	return true
}

func (h *BaseHandlers) respondToolInvokeDecodeError(c *gin.Context, id toolspkg.ToolID, err error) {
	h.respondToolError(c, toolspkg.NewToolError(
		toolspkg.ErrorCodeInvalidInput,
		id,
		fmt.Sprintf("%s: decode tool invoke request: %v", h.transportName(), err),
		fmt.Errorf("%w: %w", toolspkg.ErrToolInvalidInput, err),
		toolspkg.ReasonSchemaInvalid,
	))
}

func (e invokeEnvelope) overrides(query map[string][]string) (bool, bool) {
	override := e.SessionID != nil || e.AgentName != nil || e.TurnID != nil || e.ApprovalToken != nil
	outer := e.WorkspaceID != nil || e.Workspace != nil || e.Profile != nil
	for key := range query {
		switch strings.ToLower(key) {
		case sessionIDKey, agentNameKey, "turn_id", "approval_token":
			override = true
		case workspaceQueryKey, workspaceIDKey, profileKey, allProfilesKey:
			outer = true
		}
	}
	return override, outer
}

func (e *invokeEnvelope) decodeLocalFields(req *contract.ToolInvokeRequest) error {
	for _, field := range []struct {
		raw json.RawMessage
		dst *string
	}{
		{e.WorkspaceID, &req.WorkspaceID},
		{e.AgentName, &req.AgentName},
		{e.SessionID, &req.SessionID},
		{e.TurnID, &req.TurnID},
		{e.ApprovalToken, &req.ApprovalToken},
	} {
		if field.raw != nil {
			if err := json.Unmarshal(field.raw, field.dst); err != nil {
				return err
			}
		}
	}
	return nil
}

func remoteCallerFromVerified(verified *remotehost.VerifiedCaller) *toolspkg.RemoteCaller {
	return &toolspkg.RemoteCaller{
		VerifiedAt:     time.Now().UTC(),
		Kind:           string(verified.Kind),
		ComputerID:     string(verified.ComputerID),
		DeviceID:       string(verified.DeviceID),
		DisplayName:    verified.DisplayName,
		SessionID:      verified.SessionID,
		WorkspaceID:    verified.WorkspaceID,
		ProfileID:      verified.ProfileID,
		AgentName:      verified.AgentName,
		Title:          verified.Title,
		TurnID:         verified.TurnID,
		ToolCallID:     verified.ToolCallID,
		ReplyRequestID: verified.ReplyRequestID,
		Hop:            verified.Hop,
		Ceiling: toolspkg.CallerCeiling{
			Level:           verified.Ceiling.Level,
			WorkspaceAccess: verified.Ceiling.WorkspaceAccess,
			Tools:           verified.Ceiling.Tools,
			Approvals:       verified.Ceiling.Approvals,
			InstanceDepth:   verified.Ceiling.InstanceDepth,
		},
	}
}

type agentDestinationInput struct {
	IdempotencyKey string `json:"idempotency_key"`
	Workspace      string `json:"workspace"`
	SessionID      string `json:"session_id"`
	TerminalID     string `json:"terminal_id"`
	ID             string `json:"id"`
	Profile        string `json:"profile"`
}

func abortMissingAgentDestination(c *gin.Context) {
	c.AbortWithStatusJSON(
		http.StatusNotFound,
		contract.ErrorPayload{Code: remoteResourceNotFoundCode, Error: "Resource not found."},
	)
}

func (h *BaseHandlers) bindAgentProfile(c *gin.Context, scope *toolspkg.Scope, selector string) bool {
	if selector == "" {
		return true
	}
	if h.Profiles == nil {
		abortMissingAgentDestination(c)
		return false
	}
	profiles, err := h.Profiles.ListIdentities(c.Request.Context())
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return false
	}
	scope.ProfileID = ""
	for _, profile := range profiles {
		if (selector == profile.ID || selector == profile.Name) && profile.State != profilepkg.StateArchived {
			scope.ProfileID = profile.ID
			break
		}
	}
	if scope.ProfileID == "" {
		abortMissingAgentDestination(c)
		return false
	}
	return true
}

type terminalDestinationResolver interface {
	TerminalDestination(terminal.ID) (terminal.Destination, bool)
}

type remoteDeriveOwnerReader interface {
	RemoteDeriveOwner(context.Context, string, string, store.LineageKind) (string, string, error)
}

func (h *BaseHandlers) agentDestination(
	ctx context.Context, scope *toolspkg.Scope, id toolspkg.ToolID, input *agentDestinationInput,
) (workspaceaccess.TargetRef, bool) {
	ref := strings.TrimSpace(input.Workspace)
	workspaceID, ok := h.agentWorkspaceID(ctx, ref)
	if !ok {
		return workspaceaccess.TargetRef{}, false
	}
	matches := func(workspace, profile string) (workspaceaccess.TargetRef, bool) {
		if profile == "" || (ref != "" && workspaceID != workspace) ||
			(strings.TrimSpace(input.Profile) != "" && scope.ProfileID != profile) {
			return workspaceaccess.TargetRef{}, false
		}
		return workspaceaccess.ScopeTarget(workspace, profile), true
	}
	switch id {
	case toolspkg.ToolIDTerminalRead, toolspkg.ToolIDTerminalWrite, toolspkg.ToolIDTerminalWait,
		toolspkg.ToolIDTerminalSignal, toolspkg.ToolIDTerminalClose, toolspkg.ToolIDTerminalRequestInput:
		resolver, ok := h.Terminal.(terminalDestinationResolver)
		if !ok || input.TerminalID == "" {
			return workspaceaccess.TargetRef{}, false
		}
		owner, found := resolver.TerminalDestination(terminal.ID(input.TerminalID))
		if !found {
			return workspaceaccess.TargetRef{}, false
		}
		return matches(owner.WorkspaceID, owner.ProfileID)
	}
	if input.ID != "" && strings.HasPrefix(id.String(), "compozy__agent_instance_") {
		if h.AgentInstances == nil || h.AgentInstances.Store == nil {
			return workspaceaccess.TargetRef{}, false
		}
		instance, err := h.AgentInstances.Store.Get(ctx, input.ID)
		if err != nil || instance.ID != input.ID {
			return workspaceaccess.TargetRef{}, false
		}
		return matches(instance.WorkspaceID, instance.ProfileID)
	}
	if sessionID := strings.TrimSpace(input.SessionID); sessionID != "" {
		workspace, profile, ok := h.agentSessionOwner(ctx, scope, id, sessionID, input.IdempotencyKey)
		if !ok {
			return workspaceaccess.TargetRef{}, false
		}
		return matches(workspace, profile)
	}
	return workspaceaccess.ScopeTarget(workspaceID, scope.ProfileID), true
}

func (h *BaseHandlers) agentSessionOwner(
	ctx context.Context, scope *toolspkg.Scope, id toolspkg.ToolID, sessionID, key string,
) (string, string, bool) {
	if h.Sessions == nil {
		return "", "", false
	}
	if id == toolspkg.ToolIDSessionContinue || id == toolspkg.ToolIDSessionFork {
		reader, ok := h.Sessions.(remoteDeriveOwnerReader)
		if !ok {
			return "", "", false
		}
		kind := store.LineageKindContinue
		if id == toolspkg.ToolIDSessionFork {
			kind = store.LineageKindFork
		}
		workspace, profile, err := reader.RemoteDeriveOwner(session.WithToolActor(ctx, *scope), sessionID, key, kind)
		return workspace, profile, err == nil
	}
	info, err := h.Sessions.Status(ctx, sessionID)
	if err != nil || info == nil || info.ID != sessionID || info.Type == session.SessionTypeTriage {
		return "", "", false
	}
	return info.WorkspaceID, info.ProfileID, true
}

func (h *BaseHandlers) agentWorkspaceID(ctx context.Context, ref string) (string, bool) {
	if ref == "" || ref == workspaceaccess.UserSelector {
		return "", true
	}
	if h.Workspaces == nil {
		return "", false
	}
	ws, err := h.Workspaces.Get(ctx, ref)
	return ws.ID, err == nil && ws.ID != ""
}
