package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/apptoken"
	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	"github.com/gin-gonic/gin"
)

// browserOperatorID names a local operator that is not a registered window.
const browserOperatorID = "operator"

func browserDenied(code browser.ErrorCode) error {
	return &browser.Error{Code: code, Message: "The caller cannot perform this browser operation."}
}

// browserCallerError answers permission_denied only for a refusal. It keeps each other error, so that a failed read
// of the daemon does not look like a permission problem.
func browserCallerError(status int, err error) error {
	if status < http.StatusInternalServerError {
		return browserDenied(browser.ErrorCodePermissionDenied)
	}
	return fmt.Errorf("resolve browser caller: %w", err)
}

func (h *BaseHandlers) browserActor(c *gin.Context, op string) (browser.Actor, error) {
	ctx := c.Request.Context()
	ws := strings.TrimSpace(c.Param("workspace_id"))
	if op == statusKey || op == "catalog-stream" {
		ws = strings.TrimSpace(c.Query("workspace_id"))
	}
	credentials := agentCallerCredentialsFromRequest(c)
	agent := hasAgentCallerIdentityCredentials(credentials)
	token, app := AppTokenFromContext(ctx)
	principal, remote := remotehost.PrincipalFromContext(ctx)
	requiresOperator := browser.OperatorOperation(op) || op == "login-resolve"
	if requiresOperator && (agent || app) {
		return browser.Actor{}, browserDenied(browser.ErrorCodeOperatorOnly)
	}
	if app && (agent || remote || !browserAppAllowed(token, op, ws)) {
		return browser.Actor{}, browserDenied(browser.ErrorCodePermissionDenied)
	}

	a, err := h.browserActorScope(c, ws)
	if err != nil {
		return browser.Actor{}, err
	}
	switch {
	case remote:
		if agent || op == "desktop-relay" || op == "relay-ticket" {
			return a, browserDenied(browser.ErrorCodePermissionDenied)
		}
		return remoteBrowserActor(a, principal, op, requiresOperator)
	case app:
		a.Kind = browser.ActorApp
		a.ID = token.ID
		a.AppAllowed = true
		return a, nil
	case agent:
		return h.browserAgentActor(c.Request.Context(), a, credentials, op)
	default:
		return h.browserHumanActor(c, a)
	}
}

func browserAppAllowed(token apptoken.Token, op, ws string) bool {
	if op == statusKey && ws != "" {
		return false
	}
	return browser.AllowsApp(op) && token.RevokedAt.IsZero() && token.ID != ""
}

func (h *BaseHandlers) browserActorScope(c *gin.Context, ws string) (browser.Actor, error) {
	if ws != "" && ws != userScopeWorkspaceRef && h.Workspaces != nil {
		resolved, err := h.Workspaces.Resolve(c.Request.Context(), ws)
		if err != nil {
			return browser.Actor{}, browserCallerError(StatusForWorkspaceError(err), err)
		}
		ws = resolved.ID
	}
	resolved, err := h.resolveProfileMutationSelectionForWorkspace(c, ws)
	if err != nil {
		status := StatusForAgentIdentityError(err)
		if isProfileDomainError(err) {
			status, _ = profileErrorResponse(err)
		}
		return browser.Actor{}, browserCallerError(status, err)
	}
	return browser.Actor{ProfileID: resolved.Scope.ProfileID, WorkspaceID: ws}, nil
}

func remoteBrowserActor(
	a browser.Actor,
	principal remotehost.Principal,
	op string,
	requiresOperator bool,
) (browser.Actor, error) {
	a.Kind = browser.ActorHuman
	a.ID = string(principal.DeviceID)
	a.IsOperator = principal.Scopes[remoteproto.ScopeAdmin]
	if op == "login-resolve" || op == "certificate-trust" {
		a.IsOperator = principal.Scopes[remoteproto.ScopeBrowserW]
	}
	if requiresOperator && !a.IsOperator {
		return a, browserDenied(browser.ErrorCodeRemoteScopeDenied)
	}
	return a, nil
}

func (h *BaseHandlers) browserAgentActor(
	ctx context.Context,
	a browser.Actor,
	credentials agentidentity.Credentials,
	op string,
) (browser.Actor, error) {
	ws := a.WorkspaceID
	caller, err := h.resolveAgentCallerForWorkspace(ctx, credentials, "browser."+op, ws)
	if err != nil {
		return a, browserCallerError(StatusForAgentIdentityError(err), err)
	}
	run, err := h.Sessions.ActivePromptRun(ctx, caller.Session.ID)
	if err != nil && !errors.Is(err, session.ErrPromptNotActive) {
		return a, fmt.Errorf("read the active run of a browser caller: %w", err)
	}
	if err != nil || run.SessionID != caller.Session.ID || run.Generation <= 0 || run.RunID == "" ||
		run.ProfileID != a.ProfileID ||
		ws != "" && run.WorkspaceID != ws && (ws != userScopeWorkspaceRef || run.WorkspaceID != "") {
		return a, browserDenied(browser.ErrorCodePermissionDenied)
	}
	if browser.ProfileOperation(op) && ws == "" {
		a.WorkspaceID = run.WorkspaceID
		if a.WorkspaceID == "" {
			a.WorkspaceID = userScopeWorkspaceRef
		}
	}
	a.Kind = browser.ActorAgent
	a.ID = run.SessionID
	a.LoopRunID = run.LoopRunID
	a.TurnStartedAt = run.StartedAt
	a.RunID = run.RunID
	a.RunGeneration = uint64(run.Generation)
	return a, nil
}

func (h *BaseHandlers) browserHumanActor(c *gin.Context, a browser.Actor) (browser.Actor, error) {
	clientID := strings.TrimSpace(c.GetHeader("X-Compozy-Client-ID"))
	if clientID == "" {
		clientID = strings.TrimSpace(c.Query("client_id"))
	}
	human, err := h.bindTerminalHumanClient(
		c,
		a.WorkspaceID,
		a.ProfileID,
		clientID,
		terminalpkg.Actor{Kind: terminalpkg.ActorKindHuman, ID: browserOperatorID, ProfileID: a.ProfileID},
	)
	if err != nil {
		terminalStatus, _, _ := terminalErrorStatusCode(err)
		windowStatus, _ := windowManagerErrorStatus(err)
		return a, browserCallerError(min(terminalStatus, windowStatus), err)
	}
	a.ID = human.ID
	a.Kind = browser.ActorHuman
	a.IsOperator = true
	return a, nil
}

// A read-only transport cannot grant control, even if the same device owns the tab.
func browserViewerResult(ctx context.Context, value any) any {
	principal, remote := remotehost.PrincipalFromContext(ctx)
	if !remote || principal.Scopes[remoteproto.ScopeBrowserW] {
		return value
	}
	switch result := value.(type) {
	case browser.TabSnapshot:
		result.Viewer = &browser.TabViewer{}
		return result
	case browser.TabPage:
		for i := range result.Tabs {
			result.Tabs[i].Viewer = &browser.TabViewer{}
		}
		return result
	default:
		return value
	}
}
