package httpapi

import (
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/api/core"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

var errCrossSiteRequestForbidden = errors.New("cross-site request is forbidden")

// sameOriginFetchGuard refuses a request that a page of another site or a sibling origin started. An
// image, a script tag or a link sends no Origin header, so the origin checks do not see it, and many
// reads start programs, call providers or return project files. Typed addresses, clients without Fetch
// Metadata (CLI, SDK) and app-token callers keep access.
func sameOriginFetchGuard(c *gin.Context) {
	switch strings.ToLower(strings.TrimSpace(c.GetHeader("Sec-Fetch-Site"))) {
	case "cross-site", "same-site":
		_, app := core.AppTokenFromContext(c.Request.Context())
		// A WebSocket handshake always sends Origin, so the origin check has already admitted the page.
		if !app && !websocket.IsWebSocketUpgrade(c.Request) {
			abortForbiddenRequest(c, errCrossSiteRequestForbidden)
			return
		}
	}
	c.Next()
}
