package core

import (
	"strings"

	"github.com/compozy/compozy/internal/browser"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	"github.com/gin-gonic/gin"
)

func browserDenied(code browser.ErrorCode) error {
	return &browser.Error{Code: code, Message: "The caller cannot perform this browser operation."}
}

func (h *BaseHandlers) browserActor(c *gin.Context, op string) (browser.Actor, error) {
	ctx := c.Request.Context()
	ws := strings.TrimSpace(c.Param("workspace_id"))
	if op == "status" {
		ws = strings.TrimSpace(c.Query("workspace_id"))
	}
	credentials := agentCallerCredentialsFromRequest(c)
	agent := hasAgentCallerIdentityCredentials(credentials)
	token, app := AppTokenFromContext(ctx)
	principal, remote := remotehost.PrincipalFromContext(ctx)
	admin := browser.OperatorOperation(op)
	if (admin || op == "login-resolve") && (agent || app) {
		return browser.Actor{}, browserDenied(browser.ErrorCodeOperatorOnly)
	}
	if app && op == "status" && ws != "" {
		return browser.Actor{}, browserDenied(browser.ErrorCodePermissionDenied)
	}
	if app && (!browser.AllowsApp(op) || !token.RevokedAt.IsZero() || token.ID == "" || agent || remote) {
		return browser.Actor{}, browserDenied(browser.ErrorCodePermissionDenied)
	}
	if ws != "" && ws != "@user" && h.Workspaces != nil {
		resolved, err := h.Workspaces.Resolve(ctx, ws)
		if err != nil {
			return browser.Actor{}, browserDenied(browser.ErrorCodePermissionDenied)
		}
		ws = resolved.ID
	}
	resolved, err := h.resolveProfileMutationSelectionForWorkspace(c, ws)
	if err != nil {
		return browser.Actor{}, browserDenied(browser.ErrorCodePermissionDenied)
	}
	ctx = c.Request.Context()
	a := browser.Actor{ProfileID: resolved.Scope.ProfileID, WorkspaceID: ws}
	switch {
	case remote:
		if agent || op == "desktop-relay" || op == "relay-ticket" {
			return a, browserDenied(browser.ErrorCodePermissionDenied)
		}
		a.Kind = browser.ActorHuman
		a.ID = string(principal.DeviceID)
		a.IsOperator = principal.Scopes[remoteproto.ScopeAdmin]
		if op == "login-resolve" {
			a.IsOperator = principal.Scopes[remoteproto.ScopeBrowserW]
		}
		if (admin || op == "login-resolve") && !a.IsOperator {
			return a, browserDenied(browser.ErrorCodeRemoteScopeDenied)
		}
	case app:
		a.Kind = browser.ActorApp
		a.ID = token.ID
		a.AppAllowed = true
	case agent:
		caller, err := h.resolveAgentCallerForWorkspace(ctx, credentials, "browser."+op, ws)
		if err != nil {
			return a, browserDenied(browser.ErrorCodePermissionDenied)
		}
		run, err := h.Sessions.ActivePromptRun(ctx, caller.Session.ID)
		if err != nil || run.SessionID != caller.Session.ID || run.Generation <= 0 || run.RunID == "" ||
			run.ProfileID != a.ProfileID ||
			ws != "" && run.WorkspaceID != ws && !(ws == "@user" && run.WorkspaceID == "") {
			return a, browserDenied(browser.ErrorCodePermissionDenied)
		}
		a.Kind = browser.ActorAgent
		a.ID = run.SessionID
		a.LoopRunID = run.LoopRunID
		a.RunID = run.RunID
		a.RunGeneration = uint64(run.Generation)
	default:
		clientID := strings.TrimSpace(c.GetHeader("X-Compozy-Client-ID"))
		if clientID == "" {
			clientID = strings.TrimSpace(c.Query("client_id"))
		}
		human, err := h.bindTerminalHumanClient(
			c,
			ws,
			a.ProfileID,
			clientID,
			terminalpkg.Actor{Kind: terminalpkg.ActorKindHuman, ID: "operator", ProfileID: a.ProfileID},
		)
		if err != nil {
			return a, browserDenied(browser.ErrorCodePermissionDenied)
		}
		a.ID = human.ID
		a.Kind = browser.ActorHuman
		a.IsOperator = true
	}
	return a, nil
}
