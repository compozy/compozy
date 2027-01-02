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

const nativeAppIDKey = "app_id"

func RegisterNativeAppRoutes(api gin.IRouter, h *BaseHandlers, localSocket bool) {
	group := api.Group("/native-apps")
	group.GET("/status", h.nativeAppOperation(nativeapps.OpStatus))
	grants := group.Group("/grants")
	grants.GET("", h.nativeAppOperation(nativeapps.OpList))
	group.GET("/windows", h.nativeAppOperation(nativeapps.OpWindows))
	grants.PUT("", h.nativeAppOperation(nativeapps.OpAllow))
	grants.DELETE("", h.nativeAppOperation(nativeapps.OpRevoke))
	group.POST("/stop", h.nativeAppOperation(nativeapps.OpStop))
	group.POST("/open", h.nativeAppOperation(nativeapps.OpOpen))
	group.POST("/snapshot", h.nativeAppOperation(nativeapps.OpSnapshot))
	group.POST("/act", h.nativeAppOperation(nativeapps.OpAct))
	if localSocket {
		group.POST("/desktop-relay/ticket", h.nativeAppTicket)
		group.GET("/desktop-relay", h.nativeAppRelay)
	}
}

func nativeAppFailure(c *gin.Context, err error) {
	failure := nativeapps.Failure(err)
	c.AbortWithStatusJSON(FailureStatus(c, failure.HTTPStatus(), failure), gin.H{handlersErrorKey: failure})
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
			if op == nativeapps.OpAllow || op == nativeapps.OpRevoke || op == nativeapps.OpStop {
				nativeAppFailure(c, nativeapps.Denied())
				return
			}
			h.nativeAppAgentCall(c, op)
			return
		}
		if op == nativeapps.OpOpen || op == nativeapps.OpAct || op == nativeapps.OpSnapshot {
			nativeAppFailure(c, nativeapps.Denied())
			return
		}
		h.nativeAppOperatorCall(c, op)
	}
}

func (h *BaseHandlers) nativeAppOperatorCall(c *gin.Context, op string) {
	ctx := c.Request.Context()
	if op == nativeapps.OpStop {
		if err := h.NativeApps.Stop(ctx); err != nil {
			nativeAppFailure(c, err)
			return
		}
		c.JSON(http.StatusOK, nativeapps.Result{Effect: "stopped"})
		return
	}
	actor, err := h.browserActorScope(c, c.Query(workspaceIDKey))
	if err != nil {
		nativeAppFailure(c, nativeapps.Denied())
		return
	}
	ws := actor.WorkspaceID
	if ws == userScopeWorkspaceRef {
		if op == nativeapps.OpList && strings.TrimSpace(c.Query(agentNameKey)) == "" {
			nativeAppFailure(c, nativeapps.Denied())
			return
		}
		ws = ""
	}
	a := nativeapps.Scope{
		Operator:    true,
		AgentName:   strings.TrimSpace(c.Query(agentNameKey)),
		ProfileID:   actor.ProfileID,
		WorkspaceID: ws,
	}
	var result nativeapps.Result
	switch op {
	case nativeapps.OpAllow, nativeapps.OpRevoke:
		change := nativeapps.PermissionRequest{AppID: c.Query(nativeAppIDKey)}
		if op == nativeapps.OpAllow && c.ShouldBindJSON(&change) != nil {
			nativeAppFailure(c, nativeapps.Denied())
			return
		}
		app := nativeapps.App{AppID: change.AppID, Access: change.Access}
		err = h.NativeApps.Change(ctx, a, app, op == nativeapps.OpRevoke)
		if err == nil {
			result.Grants, err = h.NativeApps.Grants(ctx, a)
		}
	case nativeapps.OpList:
		result.Grants, err = h.NativeApps.Grants(ctx, a)
	default:
		result, err = h.NativeApps.Execute(ctx, a, op, nativeapps.Input{AppID: c.Query(nativeAppIDKey)})
	}
	if err != nil {
		nativeAppFailure(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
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
	ws := c.Query(workspaceIDKey)
	if err != nil || h.Tools == nil || run.SessionID != a.ID || run.ProfileID != a.ProfileID ||
		run.WorkspaceID != a.WorkspaceID ||
		ws != "" && ws != a.WorkspaceID && (ws != userScopeWorkspaceRef || a.WorkspaceID != "") ||
		c.Query(agentNameKey) != "" && c.Query(agentNameKey) != a.AgentName {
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
		raw, err = json.Marshal(nativeapps.Input{AppID: c.Query(nativeAppIDKey)})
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
