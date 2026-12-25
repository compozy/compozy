// Package ginutil owns process-wide Gin runtime coordination shared by Compozy transports.
package ginutil

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
)

// NewEngine constructs a traced Gin engine without emitting debug-mode setup output.
func NewEngine() *gin.Engine {
	var engine *gin.Engine
	QuietDebug(func() { engine = gin.New() })
	engine.UseEscapedPath = true
	engine.UnescapePathValues = false
	// No listener has a trusted proxy, so a client must not choose the address that the daemon reads.
	engine.ForwardedByClientIP = false
	engine.Use(traceRequests(), decodeEscapedPathParams)
	return engine
}

func decodeEscapedPathParams(context *gin.Context) {
	for index := range context.Params {
		value := context.Params[index].Value
		if strings.IndexByte(value, '%') < 0 {
			continue
		}
		decoded, err := url.PathUnescape(value)
		if err != nil {
			context.AbortWithStatus(http.StatusBadRequest)
			return
		}
		context.Params[index].Value = decoded
	}
	context.Next()
}

// QuietDebug leaves Gin's debug mode before fn constructs or registers a router. The mode does not come back, because
// Gin writes raw request URLs to stdout in that mode.
func QuietDebug(fn func()) {
	if gin.Mode() == gin.DebugMode {
		gin.SetMode(gin.ReleaseMode)
	}
	fn()
}
