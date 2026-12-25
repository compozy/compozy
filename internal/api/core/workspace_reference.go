package core

import (
	"net/http"
	"strings"

	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/gin-gonic/gin"
)

// RequireProjectReference rejects User on surfaces that require a registered project.
func (h *BaseHandlers) RequireProjectReference(c *gin.Context, raw string) bool {
	if workspacepkg.ParseRef(raw).Kind != workspacepkg.RefUser {
		return true
	}
	path := c.FullPath()
	if !strings.Contains(path, "/worktrees") && c.Query("worktree") == "" && c.Query("worktree_id") == "" {
		if strings.HasSuffix(path, "/browser/engine") {
			return true
		}
		for segment := range strings.SplitSeq(path, "/") {
			switch segment {
			case "tool-approval-grants",
				"tool-artifacts",
				"browsers", "browser-artifacts", "browser-profiles", "browser-vault-policies",
				"browser-journal", "browser-servers",
				"sessions",
				"subagents",
				"session-folders",
				"session-order",
				"window-manager",
				"loops",
				"loop-runs",
				"loop-requests",
				terminalsKey,
				"goal",
				"logs",
				"agents",
				"agent-instances",
				"tasks",
				"automation",
				"observe",
				"notifications":
				return true
			}
		}
	}
	err := workspacepkg.ErrUserScopeUnsupported
	if strings.Contains(c.FullPath(), "/worktrees") || c.Query("worktree") != "" || c.Query("worktree_id") != "" {
		err = workspacepkg.ErrUserScopeWorktreeUnsupported
	}
	h.respondError(c, http.StatusBadRequest, err)
	c.Abort()
	return false
}

// WorkspaceReferenceGuard rejects unsupported User selectors before registry lookup.
func (h *BaseHandlers) WorkspaceReferenceGuard(c *gin.Context) {
	routeRef := c.Param("workspace_id")
	if routeRef == "" && strings.Contains(c.FullPath(), "/workspaces/:id") {
		routeRef = c.Param("id")
	}
	if routeRef != "" && !h.RequireProjectReference(c, routeRef) {
		return
	}
	if c.Request != nil && c.Request.URL != nil && c.Request.URL.RawQuery != "" {
		if raw := c.Query("workspace"); raw != "" && !h.RequireProjectReference(c, raw) {
			return
		}
		if raw := c.Query("workspace_id"); raw != "" && !h.RequireProjectReference(c, raw) {
			return
		}
	}
	c.Next()
}
