package ginutil

import (
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

var (
	slowRequestThreshold atomic.Int64
	slowRequestObserver  atomic.Pointer[func(time.Duration)]
)

// SetSlowRequestThreshold sets the process threshold. Zero restores the one-second default.
func SetSlowRequestThreshold(threshold time.Duration) {
	slowRequestThreshold.Store(int64(threshold))
}

// SetSlowRequestObserver installs a nonblocking callback. Pass nil to remove it.
func SetSlowRequestObserver(observer func(time.Duration)) {
	if observer == nil {
		slowRequestObserver.Store(nil)
		return
	}
	slowRequestObserver.Store(&observer)
}

func observeSlowRequest(c *gin.Context, elapsed time.Duration, notes *requestNotes, route string) bool {
	threshold := time.Duration(slowRequestThreshold.Load())
	if threshold <= 0 {
		threshold = time.Second
	}
	if elapsed < threshold || !notes.streamedAt.IsZero() {
		return false
	}
	if c.Writer.Status() == http.StatusSwitchingProtocols || websocket.IsWebSocketUpgrade(c.Request) {
		return false
	}
	mediaType, _, _ := strings.Cut(c.Writer.Header().Get("Content-Type"), ";")
	if strings.EqualFold(strings.TrimSpace(mediaType), "text/event-stream") {
		return false
	}
	if observer := slowRequestObserver.Load(); observer != nil && !holdsRequestOpen(c, route) {
		(*observer)(elapsed)
	}
	return true
}

// Keep normal request logs for deliberate waits, but reserve the capture cooldown for unexpected latency.
// Use the target template for bridged requests. Never read the request body in the logger.
func holdsRequestOpen(c *gin.Context, route string) bool {
	switch route {
	case "/api/daemon/profile/:kind", "/api/scheduler/drain", "/api/workspaces/:workspace_id/terminals/exec":
		return true
	case "/api/workspaces/:workspace_id/sessions/:session_id/stop":
		return c.Writer.Status() != http.StatusAccepted
	case "/api/computers/setups/:setup_id":
		millis, err := strconv.Atoi(c.Query("wait_ms"))
		return c.Request.Method == http.MethodGet && err == nil && millis > 0
	case "/api/settings/mcp-servers":
		return c.Request.Method == http.MethodGet && c.DefaultQuery("status", "live") == "live"
	case "/api/automation/jobs/:id/trigger":
		wait, err := strconv.ParseBool(c.Query("wait"))
		return err == nil && wait
	case "/api/provider-usage/refresh", "/api/internal/hosted-mcp/tools/call", "/api/tools/:id/invoke":
		// These calls can wait on an external provider or a tool that runs a wait operation.
		return true
	default:
		return c.Request.Method == http.MethodPost && strings.HasSuffix(route, "/wait")
	}
}
