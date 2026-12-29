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
		for _, field := range []struct {
			raw json.RawMessage
			dst *string
		}{
			{e.WorkspaceID, &req.WorkspaceID}, {e.AgentName, &req.AgentName}, {e.SessionID, &req.SessionID}, {e.TurnID, &req.TurnID}, {e.ApprovalToken, &req.ApprovalToken},
		} {
			if field.raw != nil {
				if err := json.Unmarshal(field.raw, field.dst); err != nil {
					h.respondToolInvokeDecodeError(c, id, err)
					return contract.ToolInvokeRequest{}, nil, false
				}
			}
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
	caller := &toolspkg.RemoteCaller{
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
	req.ToolCallID, req.TurnID = caller.ToolCallID, caller.TurnID
	return req, caller, true
}

func (h *BaseHandlers) bindAgentDestination(
	c *gin.Context,
	scope *toolspkg.Scope,
	call toolspkg.CallRequest,
	caller *toolspkg.RemoteCaller,
) bool {
	ctx := c.Request.Context()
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
	var input struct {
		Workspace  string `json:"workspace"`
		SessionID  string `json:"session_id"`
		TerminalID string `json:"terminal_id"`
		ID         string `json:"id"`
		Profile    string `json:"profile"`
	}
	if err := json.Unmarshal(call.Input, &input); err != nil {
		h.respondToolInvokeDecodeError(c, call.ToolID, err)
		return false
	}
	missing := func() bool {
		c.AbortWithStatusJSON(
			http.StatusNotFound,
			contract.ErrorPayload{Code: "not_found", Error: "Resource not found."},
		)
		return false
	}
	if err := toolspkg.RequireRemoteTerminalWorkspace(call.ToolID, call.Input); err != nil {
		h.respondToolError(c, err)
		return false
	}
	if selector := strings.TrimSpace(input.Profile); selector != "" {
		if h.Profiles == nil {
			return missing()
		}
		profiles, err := h.Profiles.ListIdentities(ctx)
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
			return missing()
		}
	}
	switch call.ToolID {
	case toolspkg.ToolIDTerminalRead,
		toolspkg.ToolIDTerminalWrite,
		toolspkg.ToolIDTerminalWait,
		toolspkg.ToolIDTerminalSignal,
		toolspkg.ToolIDTerminalClose,
		toolspkg.ToolIDTerminalRequestInput:
		resolver, ok := h.Terminal.(interface {
			TerminalWorkspace(string, terminal.ID) (string, bool)
		})
		if !ok || input.TerminalID == "" {
			return missing()
		}
		workspace, found := resolver.TerminalWorkspace(scope.ProfileID, terminal.ID(input.TerminalID))
		if !found {
			return missing()
		}
		scope.WorkspaceID = workspace
		return true
	}
	if ref := strings.TrimSpace(input.Workspace); ref != "" {
		if ref != workspaceaccess.UserSelector {
			if h.Workspaces == nil {
				return missing()
			}
			ws, err := h.Workspaces.Get(ctx, ref)
			if err != nil || ws.ID == "" {
				return missing()
			}
			scope.WorkspaceID = ws.ID
		}
	} else if id := strings.TrimSpace(input.SessionID); id != "" {
		if h.Sessions == nil {
			return missing()
		}
		info, err := h.Sessions.Status(ctx, id)
		if err != nil || info == nil || info.ID != id || info.Type == session.SessionTypeTriage {
			return missing()
		}
		if strings.TrimSpace(input.Profile) != "" && scope.ProfileID != info.ProfileID {
			return missing()
		}
		scope.WorkspaceID, scope.ProfileID = info.WorkspaceID, info.ProfileID
	} else if input.ID != "" && strings.HasPrefix(call.ToolID.String(), "compozy__agent_instance_") {
		if h.AgentInstances == nil || h.AgentInstances.Store == nil {
			return missing()
		}
		instance, err := h.AgentInstances.Store.Get(ctx, input.ID)
		if err != nil {
			return missing()
		}
		if strings.TrimSpace(input.Profile) != "" && scope.ProfileID != instance.ProfileID {
			return missing()
		}
		scope.WorkspaceID, scope.ProfileID = instance.WorkspaceID, instance.ProfileID
	}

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
		case "workspace", "workspace_id", "profile", "all_profiles":
			outer = true
		}
	}
	return override, outer
}
