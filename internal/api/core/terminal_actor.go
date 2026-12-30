package core

import (
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/session"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	"github.com/compozy/compozy/internal/windowmanager"
	"github.com/gin-gonic/gin"
)

const terminalClientAttachmentHeader = "X-Compozy-Client-Token"

func (h *BaseHandlers) terminalActor(
	c *gin.Context,
	workspaceID, profileID, action string,
) (terminalpkg.Actor, bool) {
	if principal, remote := remotehost.PrincipalFromContext(c.Request.Context()); remote {
		return terminalpkg.Actor{
			Kind:      terminalpkg.ActorKindHuman,
			ID:        string(principal.DeviceID),
			ProfileID: profileID,
		}, true
	}
	credentials := agentCallerCredentialsFromRequest(c)
	if !hasAgentCallerIdentityCredentials(credentials) {
		return terminalpkg.Actor{
			Kind:      terminalpkg.ActorKindHuman,
			ID:        terminalpkg.OperatorActorID,
			ProfileID: profileID,
		}, true
	}
	caller, err := h.resolveAgentCallerForWorkspace(c.Request.Context(), credentials, action, workspaceID)
	if err != nil {
		h.respondTerminalMappedError(c, StatusForAgentIdentityError(err), err)
		return terminalpkg.Actor{}, false
	}
	if h.Sessions == nil {
		h.respondTerminalMappedError(
			c,
			StatusForAgentIdentityError(agentidentity.ErrIdentityLookupUnavailable),
			agentidentity.ErrIdentityLookupUnavailable,
		)
		return terminalpkg.Actor{}, false
	}
	run, err := h.Sessions.ActivePromptRun(c.Request.Context(), caller.Session.ID)
	if err != nil {
		if !errors.Is(err, session.ErrPromptNotActive) {
			h.respondTerminalMappedError(c, 500, err)
			return terminalpkg.Actor{}, false
		}
		h.respondTerminalMappedError(
			c,
			StatusForAgentIdentityError(agentidentity.ErrIdentityStale),
			errors.Join(agentidentity.ErrIdentityStale, err),
		)
		return terminalpkg.Actor{}, false
	}
	if run.SessionID != caller.Session.ID || run.WorkspaceID != workspaceID ||
		run.ProfileID != profileID || strings.TrimSpace(run.RunID) == "" || run.Generation <= 0 {
		h.respondTerminalMappedError(
			c,
			StatusForAgentIdentityError(agentidentity.ErrIdentityStale),
			agentidentity.ErrIdentityStale,
		)
		return terminalpkg.Actor{}, false
	}
	return terminalpkg.Actor{
		Kind: terminalpkg.ActorKindAgent, ID: caller.Session.AgentName, ProfileID: profileID,
		SessionID: caller.Session.ID, RunID: run.RunID, TurnID: run.TurnID, Generation: run.Generation,
	}, true
}

// bindTerminalHumanClient validates supplied browser proof in its registration partition and profile.
// Requests without browser identity and agent actors retain their existing identity.
func (h *BaseHandlers) bindTerminalHumanClient(
	c *gin.Context,
	workspaceID, profileID, clientID string,
	actor terminalpkg.Actor,
) (terminalpkg.Actor, error) {
	if _, remote := remotehost.PrincipalFromContext(c.Request.Context()); remote {
		// The controller's window-manager client ID is meaningful only on that controller.
		return actor, nil
	}
	if actor.Kind != terminalpkg.ActorKindHuman {
		return actor, nil
	}
	clientID = strings.TrimSpace(clientID)
	token := strings.TrimSpace(c.GetHeader(terminalClientAttachmentHeader))
	clientWorkspace, workspaceSupplied := clientAttachmentWorkspace(c, workspaceID)
	if clientID == "" && token == "" && !workspaceSupplied {
		return actor, nil
	}
	if clientID == "" || token == "" || h.WindowManager == nil {
		return terminalpkg.Actor{}, fmt.Errorf(
			"terminal browser identity is incomplete: %w",
			windowmanager.ErrClientUnauthorized,
		)
	}
	service, err := h.WindowManager.WindowManagerFor(profileID)
	if err != nil {
		return terminalpkg.Actor{}, fmt.Errorf("resolve terminal browser identity: %w", err)
	}
	if err := service.AuthorizeClient(
		c.Request.Context(),
		clientWorkspace,
		windowmanager.ClientID(clientID),
		token,
	); err != nil {
		return terminalpkg.Actor{}, fmt.Errorf("authorize terminal browser identity: %w", err)
	}
	actor.ID = clientID
	return actor, nil
}

func (h *BaseHandlers) terminalCredentialCaller(c *gin.Context, actor terminalpkg.Actor) bool {
	if _, app := AppTokenFromContext(c.Request.Context()); app || actor.Kind != terminalpkg.ActorKindAgent {
		h.respondTerminalError(c, credential.ErrSessionRequired)
		return false
	}
	return true
}
