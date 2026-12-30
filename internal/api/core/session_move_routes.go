package core

import (
	"mime/multipart"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/apptoken"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/sessionmove"
)

const SessionMovesPath = "/session-moves"

func RegisterSessionMoveRoutes(routes gin.IRouter, h *BaseHandlers) {
	routes.POST("", h.StartComputerMove)
	routes.POST("/preflight", h.PreflightComputerMove)
	routes.GET("", h.ListComputerMoves)
	routes.GET("/resolve", h.ResolveComputerMoveChain)
	routes.GET("/:move_id", h.GetComputerMove)
	routes.POST("/:move_id/cancel", h.CancelComputerMove)
	routes.POST("/:move_id/confirm", h.ConfirmComputerMove)
	routes.POST("/requests/:request_id/dismiss", h.DismissComputerMove)
}

func RegisterSessionReleaseRoutes(routes gin.IRouter, h *BaseHandlers) {
	routes.GET("/sessions/:session_id/release-checkout/preview", h.PreviewReleaseCheckout)
	routes.POST("/sessions/:session_id/release-checkout", h.ReleaseCheckout)
}

func (h *BaseHandlers) StartComputerMove(c *gin.Context) {
	if !h.moveOperator(c) || !h.moveReady(c) {
		return
	}
	var input contract.StartComputerMoveRequest
	if err := c.ShouldBindJSON(&input); err != nil {
		respondMoveError(c, invalidMoveBody())
		return
	}
	result, err := h.MoveCoordinator.Start(c.Request.Context(), input)
	respondMove(c, http.StatusAccepted, result, err)
}

func (h *BaseHandlers) PreflightComputerMove(c *gin.Context) {
	if !h.moveOperator(c) || !h.moveReady(c) {
		return
	}
	var input contract.StartComputerMoveRequest
	if err := c.ShouldBindJSON(&input); err != nil {
		respondMoveError(c, invalidMoveBody())
		return
	}
	result, err := h.MoveCoordinator.Preflight(c.Request.Context(), input)
	respondMove(c, http.StatusOK, result, err)
}

func (h *BaseHandlers) GetComputerMove(c *gin.Context) {
	if !h.moveReady(c) {
		return
	}
	_, remote := remotehost.PrincipalFromContext(c.Request.Context())
	_, app := AppTokenFromContext(c.Request.Context())
	localOnly := remote || app || hasAgentCallerIdentityCredentials(agentCallerCredentialsFromRequest(c))
	result, err := h.MoveCoordinator.Status(c.Request.Context(), c.Param("move_id"), localOnly)
	respondMove(c, http.StatusOK, result, err)
}

func (h *BaseHandlers) ListComputerMoves(c *gin.Context) {
	if !h.moveReady(c) {
		return
	}
	state := c.Query("state")
	if state != "" && state != openState {
		respondMoveError(c, invalidMoveBody())
		return
	}
	_, remote := remotehost.PrincipalFromContext(c.Request.Context())
	_, app := AppTokenFromContext(c.Request.Context())
	localOnly := remote || app || hasAgentCallerIdentityCredentials(agentCallerCredentialsFromRequest(c))
	result, err := h.MoveCoordinator.List(c.Request.Context(), state == openState, localOnly)
	respondMove(c, http.StatusOK, result, err)
}

func (h *BaseHandlers) CancelComputerMove(c *gin.Context) {
	if !h.moveOperator(c) || !h.moveReady(c) {
		return
	}
	result, err := h.MoveCoordinator.Cancel(c.Request.Context(), c.Param("move_id"))
	respondMove(c, http.StatusOK, contract.CancelComputerMoveResponse{Phase: result.Phase}, err)
}

func (h *BaseHandlers) ComputerMovePeer(operation string) gin.HandlerFunc {
	return func(c *gin.Context) {
		p, remote := remotehost.PrincipalFromContext(c.Request.Context())
		if p.Browser {
			RespondRemoteError(c, remotehost.OperatorRouteRejection("/c/local"+c.Request.URL.Path, true))
			return
		}
		if !remote {
			RespondRemoteError(c, remotehost.ErrRouteNotRemote)
			return
		}
		if !h.moveReady(c) {
			return
		}
		ctx, req, id := c.Request.Context(), c.Request, c.Param("move_id")
		if operation == dismissAction {
			id = c.Param("request_id")
		}
		peer := h.MoveCoordinator.Peer()
		if protocol := req.Header.Get(sessionmove.ProtocolHeader); protocol != "" {
			if _, err := remoteproto.MoveProtocol(protocol); err != nil {
				respondMoveError(c, err)
				return
			}
		}
		grant := session.MoveGrant{DeviceID: string(p.DeviceID), AccountID: peer.Identity().AccountID}
		for scope, granted := range p.Scopes {
			if granted {
				grant.Scopes = append(grant.Scopes, scope)
			}
		}
		switch operation {
		case "payload":
			attempt, err := sessionmove.PayloadAttempt(c.Query("attempt"))
			if err != nil {
				respondMoveError(c, err)
				return
			}
			boundary := multipart.NewWriter(c.Writer).Boundary()
			c.Header("Content-Type", "multipart/mixed; boundary="+boundary)
			c.Header(cacheControlHeader, cacheControlNoStore)
			if err := peer.Payload(ctx, id, attempt, c.Writer, boundary); err != nil && !c.Writer.Written() {
				c.Writer.Header().Del("Content-Type")
				respondMoveError(c, err)
			}
		case "prepare":
			result, err := peer.Prepare(ctx, id, req.Header.Get(sessionmove.ControllerHeader),
				req.Header.Get("Content-Type"), req.Body, grant)
			respondMove(c, http.StatusOK, result, err)
		default:
			result, err := peer.Dispatch(ctx, operation, id, grant, req.Body)
			respondMove(c, http.StatusOK, result, err)
		}
	}
}

func (h *BaseHandlers) moveOperator(c *gin.Context) bool {
	ctx := c.Request.Context()
	if p, remote := remotehost.PrincipalFromContext(ctx); remote {
		RespondRemoteError(c, remotehost.OperatorRouteRejection("/c/local"+c.Request.URL.Path, p.Browser))
		return false
	}
	return h.moveOperatorIdentity(c)
}

func (h *BaseHandlers) moveOperatorIdentity(c *gin.Context) bool {
	_, app := AppTokenFromContext(c.Request.Context())
	auth := strings.Fields(c.Request.Header.Get("Authorization"))
	appBearer := len(auth) == 2 && strings.EqualFold(auth[0], "Bearer") && apptoken.HasPrefix(auth[1])
	if app || appBearer || hasAgentCallerIdentityCredentials(agentCallerCredentialsFromRequest(c)) {
		c.AbortWithStatusJSON(
			http.StatusForbidden,
			sessionmove.ErrorResponse{Code: "move_operator_only", Error: "Only the operator can move a session."},
		)
		return false
	}
	return true
}

func (h *BaseHandlers) moveReady(c *gin.Context) bool {
	if h.MoveCoordinator != nil {
		return true
	}
	c.AbortWithStatusJSON(
		http.StatusServiceUnavailable,
		sessionmove.ErrorResponse{Code: "move_target_not_admitting", Error: "Session moves are unavailable."},
	)
	return false
}

func invalidMoveBody() error {
	return &session.MoveError{Code: cmdPaletteInvalidRequestError}
}

func respondMove(c *gin.Context, status int, value any, err error) {
	c.Header(cacheControlHeader, cacheControlNoStore)
	if err == nil {
		c.JSON(status, value)
		return
	}
	respondMoveError(c, err)
}

func respondMoveError(c *gin.Context, err error) {
	failure := sessionmove.Failure(err)
	c.AbortWithStatusJSON(FailureStatus(c, failure.Status, err), sessionmove.ErrorResponse{
		Code:            failure.Code,
		Error:           failure.Message,
		Computer:        failure.Computer,
		Scope:           failure.Scope,
		Writers:         failure.Writers,
		Preview:         failure.Preview,
		WritersRevision: failure.WritersRevision,
		Status:          failure.ComputerMoveRefusal.Status,
		SupersededBy:    failure.SupersededBy,
	})
}
