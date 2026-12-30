package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/session"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/gin-gonic/gin"
)

const (
	agentActionMe            = "agent.me"
	agentActionSessionCreate = "session.create"
)

var errAgentIdentityUnavailable = errors.New("api: session service is not configured")

// StatusForAgentIdentityError maps agent identity failures to transport statuses.
func StatusForAgentIdentityError(err error) int {
	switch {
	case err == nil:
		return http.StatusOK
	case errors.Is(err, errAgentIdentityUnavailable),
		errors.Is(err, agentidentity.ErrIdentityLookupUnavailable),
		errors.Is(err, workspacepkg.ErrWorkspaceResolverUnavailable):
		return http.StatusServiceUnavailable
	case errors.Is(err, workspacepkg.ErrWorkspaceNotFound):
		return http.StatusNotFound
	case errors.Is(err, agentidentity.ErrIdentityUnauthorized):
		return http.StatusForbidden
	case errors.Is(err, agentidentity.ErrIdentityRequired),
		errors.Is(err, agentidentity.ErrIdentityMismatch),
		errors.Is(err, agentidentity.ErrIdentityStale):
		return http.StatusUnauthorized
	default:
		return http.StatusInternalServerError
	}
}

// AgentMe returns the daemon-validated caller identity for agent-facing UDS operations.
func (h *BaseHandlers) AgentMe(c *gin.Context) {
	caller, ok := h.requireAgentCaller(c, agentActionMe)
	if !ok {
		return
	}
	payload := agentMePayloadFromCaller(caller, h.Config.Session.Spawn.MaxChildren)
	payload.Session.StartedBy = AgentSessionCreator(
		c.Request.Context(),
		sessionInfoFromAgentCaller(caller),
		h.WorkspaceAccess,
	)
	h.enrichAgentMePayload(c.Request.Context(), caller, &payload)
	c.JSON(http.StatusOK, contract.AgentMeResponse{Me: contract.NormalizeAgentMePayload(payload)})
}

func (h *BaseHandlers) requireAgentCaller(
	c *gin.Context,
	action string,
) (agentidentity.Caller, bool) {
	caller, err := h.resolveAgentCaller(
		c.Request.Context(),
		agentCallerCredentialsFromRequest(c),
		action,
	)
	if err != nil {
		h.respondError(c, StatusForAgentIdentityError(err), err)
		return agentidentity.Caller{}, false
	}
	return caller, true
}

func (h *BaseHandlers) resolveAgentCaller(
	ctx context.Context,
	credentials agentidentity.Credentials,
	action string,
) (agentidentity.Caller, error) {
	return h.resolveAgentCallerForWorkspace(ctx, credentials, action, "")
}

func (h *BaseHandlers) resolveAgentCallerForWorkspace(
	ctx context.Context,
	credentials agentidentity.Credentials,
	action string,
	expectedWorkspaceRef string,
) (agentidentity.Caller, error) {
	if h == nil || h.Sessions == nil {
		return agentidentity.Caller{}, errAgentIdentityUnavailable
	}
	caller, err := agentidentity.Resolve(ctx, agentidentity.ResolveOptions{
		Credentials: credentials,
		Lookup:      h.agentSessionLookup,
		OriginKind:  originKindForTransport(h.transportName()),
		OriginRef:   strings.TrimSpace(action),
	})
	if err != nil {
		return agentidentity.Caller{}, err
	}
	expectedWorkspaceID, err := h.resolveExpectedWorkspaceID(ctx, expectedWorkspaceRef)
	if err != nil {
		return agentidentity.Caller{}, err
	}
	if expectedWorkspaceRef == "" ||
		(expectedWorkspaceID != workspaceaccess.UserSelector && expectedWorkspaceID == caller.Session.WorkspaceID) {
		return caller, nil
	}
	if err := agentidentity.ValidateWorkspaceAccess(ctx, h.WorkspaceAccess, workspaceAccessRequestForCaller(
		caller,
		expectedWorkspaceID,
	)); err != nil {
		return agentidentity.Caller{}, err
	}
	return caller, nil
}

func workspaceAccessRequestForCaller(
	caller agentidentity.Caller,
	targetWorkspaceID string,
) workspaceaccess.Request {
	return workspaceaccess.Request{
		Actor: workspaceaccess.ActorRef{
			Kind:        workspaceaccess.ActorAgentSession,
			SessionID:   caller.Session.ID,
			WorkspaceID: caller.Session.WorkspaceID,
			AgentName:   caller.Session.AgentName,
		},
		Target: workspaceaccess.ScopeTarget(targetWorkspaceID, caller.Session.ProfileID),
		Seam:   workspaceaccess.SeamIdentity,
	}
}

func (h *BaseHandlers) resolveExpectedWorkspaceID(ctx context.Context, ref string) (string, error) {
	target := strings.TrimSpace(ref)
	if target == workspaceaccess.UserSelector {
		return target, nil
	}
	if target == "" {
		return "", nil
	}
	if h.Workspaces == nil {
		return "", fmt.Errorf(
			"api: workspace service is not configured: %w",
			workspacepkg.ErrWorkspaceResolverUnavailable,
		)
	}
	resolved, err := h.Workspaces.Resolve(ctx, target)
	if err != nil {
		return "", fmt.Errorf("api: resolve requested workspace %q: %w", target, err)
	}
	workspaceID := strings.TrimSpace(resolved.ID)
	if workspaceID == "" {
		return "", fmt.Errorf("api: resolved workspace %q has no id", target)
	}
	return workspaceID, nil
}

func (h *BaseHandlers) agentSessionLookup(
	ctx context.Context,
	sessionID string,
) (agentidentity.SessionSnapshot, error) {
	info, err := h.Sessions.Status(ctx, sessionID)
	if err != nil {
		return agentidentity.SessionSnapshot{}, err
	}
	return agentidentity.SessionSnapshotFromInfo(info), nil
}

func (h *BaseHandlers) instanceActor(c *gin.Context) (workspaceaccess.ActorRef, bool) {
	authenticated := hasAgentCallerIdentityCredentials(agentCallerCredentialsFromRequest(c))
	var snapshot agentidentity.SessionSnapshot
	if authenticated {
		caller, ok := h.requireAgentCaller(c, "agent instances")
		if !ok {
			return workspaceaccess.ActorRef{}, false
		}
		snapshot = *caller.Session
	} else if marker := strings.TrimSpace(c.GetHeader(agentidentity.HeaderShellSession)); marker != "" {
		var active, ok bool
		snapshot, active, ok = h.instanceShellSession(c, marker)
		if !ok {
			return workspaceaccess.ActorRef{}, false
		}
		if !active {
			return workspaceaccess.ActorRef{Kind: workspaceaccess.ActorHuman, Operator: true}, true
		}
	} else {
		return workspaceaccess.ActorRef{Kind: workspaceaccess.ActorHuman, Operator: true}, true
	}
	actor := workspaceaccess.ActorRef{
		Kind:        workspaceaccess.ActorAgentSession,
		SessionID:   snapshot.ID,
		ProfileID:   snapshot.ProfileID,
		WorkspaceID: snapshot.WorkspaceID,
		AgentName:   snapshot.AgentName,
	}
	// ControlsInReach also uses the level for targets outside the home workspace.
	if authenticated {
		actor.Level = snapshot.EffectivePermissions
		actor.WorkspaceAccess = snapshot.EffectiveWorkspaceAccess
		actor.InstanceControl = actor.Level == string(compozyconfig.PermissionModeApproveAll)
	}
	return actor, true
}

// A shell can narrow access to its active session. It cannot grant instance control.
//
// A local shell marker that names no session, such as the agent name of a check-in source script, can only
// read. It reads as a terminal without the variables does. Each other method stays refused, so the marker
// never gives a script a state change or an operator decision. A marker of a session that has ended stays
// refused for reads too, so it cannot read wider than that session could. The CLI sends a session ID as an
// identity, so the ID of a deleted session does not arrive here as a marker alone. A direct client that sends
// only such a marker gets no more than a request without the marker. The second result is false for such a
// read.
func (h *BaseHandlers) instanceShellSession(
	c *gin.Context, marker string,
) (agentidentity.SessionSnapshot, bool, bool) {
	ctx := c.Request.Context()
	_, remote := remotehost.PrincipalFromContext(ctx)
	if !remote && session.ActingRemoteCaller(ctx) == nil && h.Sessions != nil {
		snapshot, err := agentidentity.ResolveShell(ctx, h.agentSessionLookup, marker)
		if err == nil {
			return snapshot, true, true
		}
		if !errors.Is(err, agentidentity.ErrIdentityStale) {
			h.respondError(c, StatusForAgentIdentityError(err), err)
			return agentidentity.SessionSnapshot{}, false, false
		}
		if method := c.Request.Method; errors.Is(err, session.ErrSessionNotFound) &&
			(method == http.MethodGet || method == http.MethodHead) {
			return agentidentity.SessionSnapshot{}, false, true
		}
	}
	c.JSON(http.StatusForbidden, contract.ErrorPayload{
		Code: personOnlyErrorCode, Error: "Use an active agent session or an operator terminal.",
	})
	return agentidentity.SessionSnapshot{}, false, false
}

func agentCallerCredentialsFromRequest(c *gin.Context) agentidentity.Credentials {
	if c == nil || c.Request == nil {
		return agentidentity.Credentials{}
	}
	return agentidentity.Credentials{
		SessionID: c.GetHeader(agentidentity.HeaderSessionID),
		AgentName: c.GetHeader(agentidentity.HeaderAgent),
	}
}

func hasAgentCallerIdentityCredentials(credentials agentidentity.Credentials) bool {
	return strings.TrimSpace(credentials.SessionID) != "" || strings.TrimSpace(credentials.AgentName) != ""
}

func agentMePayloadFromCaller(caller agentidentity.Caller, spawnMaxChildren int) contract.AgentMePayload {
	payload := contract.AgentMePayload{
		Self: contract.AgentIdentityPayload{
			SessionID: caller.Session.ID,
			AgentName: caller.Session.AgentName,
			Provider:  caller.Session.Provider,
			Model:     caller.Session.Model,
		},
		Workspace: contract.AgentWorkspacePayload{
			ID:      caller.Session.WorkspaceID,
			RootDir: caller.Session.WorkspacePath,
		},
		Session: contract.AgentSessionPayload{
			ID:        caller.Session.ID,
			Name:      caller.Session.Name,
			Type:      caller.Session.Type,
			State:     caller.Session.State,
			Lineage:   contract.SessionLineagePayloadWithSpawnDefault(caller.Session.Lineage, spawnMaxChildren),
			CreatedAt: caller.Session.CreatedAt,
			UpdatedAt: caller.Session.UpdatedAt,
		},
	}
	return contract.NormalizeAgentMePayload(payload)
}
