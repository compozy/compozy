package core

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
)

func (h *BaseHandlers) PreviewReleaseCheckout(c *gin.Context) {
	if !h.releaseCheckoutPrincipal(c, remoteproto.ScopeFilesR) || !h.moveReady(c) {
		return
	}
	result, err := h.MoveCoordinator.PreviewLocalCheckout(c.Request.Context(), c.Param("session_id"))
	respondMove(c, http.StatusOK, result, err)
}

func (h *BaseHandlers) ReleaseCheckout(c *gin.Context) {
	if !h.releaseCheckoutPrincipal(c, remoteproto.ScopeFilesW) || !h.moveReady(c) {
		return
	}
	var request contract.ReleaseCheckoutRequest
	if err := c.ShouldBindJSON(&request); err != nil || request.PreviewDigest == "" {
		respondMoveError(c, invalidMoveBody())
		return
	}
	result, err := h.MoveCoordinator.ReleaseLocalCheckout(
		c.Request.Context(),
		c.Param("session_id"),
		request.PreviewDigest,
	)
	respondMove(c, http.StatusOK, result, err)
}

func (h *BaseHandlers) releaseCheckoutPrincipal(c *gin.Context, scope remoteproto.Scope) bool {
	if !h.moveOperatorIdentity(c) {
		return false
	}
	principal, remote := remotehost.PrincipalFromContext(c.Request.Context())
	if !remote {
		return true
	}
	if principal.Browser {
		RespondRemoteError(c, remotehost.OperatorRouteRejection("/c/local"+c.Request.URL.Path, true))
		return false
	}
	for _, required := range []remoteproto.Scope{remoteproto.ScopeSessions, scope} {
		if err := remotehost.CheckScope(principal, required); err != nil {
			RespondRemoteError(c, err)
			return false
		}
	}
	return true
}

func (h *BaseHandlers) ResolveComputerMoveChain(c *gin.Context) {
	if !h.moveReady(c) {
		return
	}
	ctx := c.Request.Context()
	principal, remote := remotehost.PrincipalFromContext(ctx)
	_, app := AppTokenFromContext(ctx)
	agent := hasAgentCallerIdentityCredentials(agentCallerCredentialsFromRequest(c))
	localStart := remote || app || agent
	// A hosted browser may follow the journal from its host. Other scoped readers
	// keep status's local-only reach and receive the last location they verified.
	localOnly := (remote && !principal.Browser) || app || agent
	result, err := h.MoveCoordinator.ResolveChain(
		ctx,
		c.Query("computer"),
		c.Query("session_id"),
		localStart,
		localOnly,
	)
	respondMove(c, http.StatusOK, result, err)
}
