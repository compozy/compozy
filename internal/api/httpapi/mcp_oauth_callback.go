package httpapi

import (
	"errors"
	"net/http"

	"github.com/compozy/compozy/internal/api/requestorigin"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/gin-gonic/gin"
)

var errLoopbackMCPCallbackRequired = errors.New(
	"automatic MCP OAuth callback is disabled unless the daemon is bound to a loopback host; use manual exchange",
)

func (h *Handlers) completeMCPAuthCallback(c *gin.Context) {
	if !requestorigin.IsLoopbackHost(requestorigin.CanonicalHost(h.boundHost)) {
		recordRefusal(c, errLoopbackMCPCallbackRequired)
		core.RespondError(c, http.StatusForbidden, errLoopbackMCPCallbackRequired, false)
		return
	}
	h.CompleteSettingsMCPAuthCallback(c)
}
