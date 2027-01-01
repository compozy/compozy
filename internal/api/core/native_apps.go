package core

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/nativeapps"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/session"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/gin-gonic/gin"
)

func RegisterNativeAppRoutes(api gin.IRouter, h *BaseHandlers, localSocket bool) {
	group := api.Group("/native-apps")
	group.GET("/status", h.nativeAppOperation("status"))
	group.GET("/grants", h.nativeAppOperation("list"))
	group.GET("/windows", h.nativeAppOperation("windows"))
	group.PUT("/grants", h.nativeAppOperation("allow"))
	group.DELETE("/grants", h.nativeAppOperation("revoke"))
	group.POST("/stop", h.nativeAppOperation("stop"))
	for _, op := range []string{"open", "snapshot", "act"} {
		group.POST("/"+op, h.nativeAppOperation(op))
	}
	if localSocket {
		group.POST("/desktop-relay/ticket", h.nativeAppTicket)
		group.GET("/desktop-relay", h.nativeAppRelay)
	}
}

func nativeAppFailure(c *gin.Context, err error) {
	failure := nativeapps.Failure(err)
	c.AbortWithStatusJSON(FailureStatus(c, failure.HTTPStatus(), failure), gin.H{"error": failure})
}

func localNativeCaller(c *gin.Context) bool {
	ctx := c.Request.Context()
	_, app := AppTokenFromContext(ctx)
	_, remote := remotehost.PrincipalFromContext(ctx)
	return !app && !remote && session.ActingRemoteCaller(ctx) == nil
}
func nativeAppAgent(c *gin.Context) bool {
	return hasAgentCallerIdentityCredentials(agentCallerCredentialsFromRequest(c)) ||
		strings.TrimSpace(c.GetHeader(agentidentity.HeaderShellSession)) != ""
}

func (h *BaseHandlers) nativeAppOperation(op string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !localNativeCaller(c) {
			nativeAppFailure(c, nativeapps.Denied())
			return
		}
		if h.NativeApps == nil {
			nativeAppFailure(c, nativeapps.Disabled("desktop_app_required"))
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 512<<10)
		if nativeAppAgent(c) {
			if op == "allow" || op == "revoke" || op == "stop" {
				nativeAppFailure(c, nativeapps.Denied())
				return
			}
			h.nativeAppAgentCall(c, op)
			return
		}
		if op == "open" || op == "act" || op == "snapshot" {
			nativeAppFailure(c, nativeapps.Denied())
			return
		}
		ctx := c.Request.Context()
		if op == "stop" {
			h.NativeApps.Stop()
			c.JSON(http.StatusOK, nativeapps.Result{Effect: "stopped"})
			return
		}
		actor, err := h.browserActorScope(c, c.Query("workspace_id"))
		if err != nil {
			nativeAppFailure(c, nativeapps.Denied())
			return
		}
		ws := actor.WorkspaceID
		if ws == userScopeWorkspaceRef {
			ws = ""
		}
		a := nativeapps.Scope{
			Operator:    true,
			AgentName:   strings.TrimSpace(c.Query("agent_name")),
			ProfileID:   actor.ProfileID,
			WorkspaceID: ws,
		}
		var result nativeapps.Result
		switch op {
		case "allow", "revoke":
			change := nativeapps.PermissionRequest{AppID: c.Query("app_id")}
			if op == "allow" && c.ShouldBindJSON(&change) != nil {
				nativeAppFailure(c, nativeapps.Denied())
				return
			}
			app := nativeapps.App{AppID: change.AppID, Access: change.Access}
			err = h.NativeApps.Change(ctx, a, app, op == "revoke")
			if err == nil {
				result.Grants, err = h.NativeApps.Grants(ctx, a)
			}
		case "list":
			result.Grants, err = h.NativeApps.Grants(ctx, a)
		default:
			result, err = h.NativeApps.Execute(ctx, a, op, nativeapps.Input{AppID: c.Query("app_id")})
		}
		if err != nil {
			nativeAppFailure(c, err)
			return
		}
		c.JSON(http.StatusOK, result)
	}
}

// Agent HTTP and socket requests use the registry so that hooks and approval use the same bound input.
func (h *BaseHandlers) nativeAppAgentCall(c *gin.Context, op string) {
	caller, ok := h.requireAgentCaller(c, "native-apps."+op)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	a := caller.Session
	run, err := h.Sessions.ActivePromptRun(ctx, a.ID)
	ws := c.Query("workspace_id")
	if err != nil || h.Tools == nil || run.SessionID != a.ID || run.ProfileID != a.ProfileID ||
		run.WorkspaceID != a.WorkspaceID ||
		ws != "" && ws != a.WorkspaceID && !(ws == userScopeWorkspaceRef && a.WorkspaceID == "") ||
		c.Query("agent_name") != "" && c.Query("agent_name") != a.AgentName {
		nativeAppFailure(c, nativeapps.Denied())
		return
	}
	var raw json.RawMessage
	if c.Request.Method == http.MethodPost {
		if c.ShouldBindJSON(&raw) != nil {
			nativeAppFailure(c, nativeapps.Denied())
			return
		}
	} else {
		raw, err = json.Marshal(nativeapps.Input{AppID: c.Query("app_id")})
		if err != nil {
			nativeAppFailure(c, err)
			return
		}
	}
	scope := toolspkg.Scope{ProfileID: a.ProfileID, SessionID: a.ID, WorkspaceID: a.WorkspaceID, AgentName: a.AgentName,
		RunID: run.RunID, Generation: run.Generation}
	result, err := h.Tools.Call(ctx, scope, toolspkg.CallRequest{
		ToolID:      toolspkg.ToolID("compozy__native_app_" + op),
		SessionID:   a.ID,
		WorkspaceID: a.WorkspaceID,
		AgentName:   a.AgentName,
		RunID:       run.RunID,
		Generation:  run.Generation,
		Input:       raw,
	})
	if err != nil {
		if failure, ok := errors.AsType[*nativeapps.Error](err); ok {
			nativeAppFailure(c, failure)
			return
		}
		h.respondToolError(c, err)
		return
	}
	c.Data(http.StatusOK, "application/json", result.Structured)
}
