package core

import (
	"fmt"
	"net/http"
	"path"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/retired"
	"github.com/gin-gonic/gin"
)

const (
	// RetiredTaskSurfaceCode is the machine-readable code returned by removed Task routes.
	RetiredTaskSurfaceCode = "task_surface_removed"

	RetiredReplacementLoopExecutions   = "/api/workspaces/{workspace_id}/loop-runs/{run_id}/executions"
	RetiredReplacementQueuedExecutions = "/api/loop-executions?status=queued"
	RetiredReplacementObserveOverview  = "/api/observe/overview"
	RetiredReplacementAgentContext     = "/api/agent/context"
	RetiredReplacementLoops            = "/api/workspaces/{workspace_id}/loops"
)

type retiredRoutePrefix struct {
	prefix      string
	replacement string
}

var retiredTaskRoutePrefixes = []retiredRoutePrefix{
	{prefix: "/api/tasks", replacement: RetiredReplacementLoopExecutions},
	{prefix: "/api/task-runs", replacement: RetiredReplacementLoopExecutions},
	{prefix: "/api/task-reviews", replacement: RetiredReplacementLoopExecutions},
	{prefix: "/api/runs", replacement: RetiredReplacementLoopExecutions},
	{prefix: "/api/observe/tasks", replacement: RetiredReplacementObserveOverview},
	{prefix: "/api/agent/tasks", replacement: RetiredReplacementAgentContext},
	{prefix: "/api/agent/coordinator/config", replacement: RetiredReplacementLoops},
	{prefix: "/api/scheduler/backlog", replacement: RetiredReplacementQueuedExecutions},
}

// RetiredTaskSurfacePayload builds the 410 Gone error payload for a retired Task surface.
func RetiredTaskSurfacePayload(replacement string) contract.RetiredSurfaceErrorPayload {
	return contract.RetiredSurfaceErrorPayload{
		Code:        RetiredTaskSurfaceCode,
		Message:     fmt.Sprintf("Tasks were removed in %s.", retired.RemovalVersion),
		Replacement: replacement,
	}
}

// RetiredTaskRoutesMiddleware intercepts removed Task API prefixes on HTTP and UDS
// transports with 410 Gone before route dispatch without polluting live route tables.
func RetiredTaskRoutesMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if replacement, ok := retiredTaskRouteReplacement(c.Request.URL.Path); ok {
			c.AbortWithStatusJSON(http.StatusGone, RetiredTaskSurfacePayload(replacement))
			return
		}
		c.Next()
	}
}

func retiredTaskRouteReplacement(rawPath string) (string, bool) {
	cleaned := path.Clean("/" + strings.TrimSpace(rawPath))
	for _, entry := range retiredTaskRoutePrefixes {
		if cleaned == entry.prefix || strings.HasPrefix(cleaned, entry.prefix+"/") {
			return entry.replacement, true
		}
	}
	return "", false
}
