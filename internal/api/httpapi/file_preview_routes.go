package httpapi

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/core"
	"github.com/gin-gonic/gin"
)

// registerFilePreviewRoutes mounts the preview reads outside the /api group: a page picks its own
// query parameters, and the group resolves some of them as workspace references.
func registerFilePreviewRoutes(router gin.IRouter, handlers *Handlers) {
	previews := router.Group(
		"", browserRequestProtectionMiddleware(handlers.boundHost), loopbackAPIGuard(handlers.boundHost),
	)
	previews.GET(core.FilePreviewRoute, handlers.ServeFilePreview)
	previews.HEAD(core.FilePreviewRoute, handlers.ServeFilePreview)
}

// filePreviewBoundary runs first. It denies framing and embedding by another site to every response
// except a preview, whose page has an opaque origin. It also hides the token of a preview URL from
// everything that can print a request, such as panic recovery.
func filePreviewBoundary() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		if c.FullPath() != core.FilePreviewRoute {
			c.Header("X-Frame-Options", "DENY")
			c.Header("Cross-Origin-Resource-Policy", "same-origin")
		}
		if !strings.HasPrefix(c.Request.URL.Path, contract.FilePreviewPathPrefix) {
			return
		}
		request := c.Request.Clone(c.Request.Context())
		request.URL = &url.URL{Path: contract.FilePreviewPathPrefix + "redacted"}
		request.RequestURI = request.URL.Path
		// The token is the only credential, so an ambient one must not reach the handler either.
		for _, name := range []string{"Authorization", "Cookie", "Referer"} {
			request.Header.Del(name)
		}
		c.Request = request
	}
}

// outsideFilePreviews skips an origin check for preview reads. The page has an opaque origin, so its
// modules, fonts and fetches send "Origin: null", which every other route must keep refusing.
func outsideFilePreviews(check gin.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.FullPath() == core.FilePreviewRoute &&
			(c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead) {
			return
		}
		check(c)
	}
}
