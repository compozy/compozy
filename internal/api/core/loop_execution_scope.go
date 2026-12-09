package core

import (
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/gin-gonic/gin"
)

func (h *BaseHandlers) loopExecutionScope(c *gin.Context) (execution.Scope, bool) {
	workspaceID := strings.TrimSpace(c.Param("workspace_id"))
	if workspaceID == "" && !h.requireOperatorOrGrantedAgent(c, "aggregate loop executions") {
		return execution.Scope{}, false
	}
	resolved, err := h.resolveProfileReadSelectionForWorkspace(c, workspaceID)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return execution.Scope{}, false
	}
	if workspaceID != "" {
		breadth, err := parseWorkspaceBreadth(c, workspaceID, breadthEncoding{Selector: workspaceIDKey}, h.Workspaces)
		if err != nil {
			h.respondLoopExecutionError(c, fmt.Errorf("%w: %v", execution.ErrValidation, err))
			return execution.Scope{}, false
		}
		return execution.Scope{ReadScope: resolved.Scope, WorkspaceID: breadth.WorkspaceID}, true
	}
	all, err := ParseOptionalBool(c.Query("all_workspaces"))
	ids := c.QueryArray("workspace_id")
	if err != nil || len(c.Request.URL.Query()["all_workspaces"]) > 1 || !all && len(ids) == 0 ||
		c.Request.URL.Query().Has("workspace_ids") {
		h.respondLoopExecutionError(
			c,
			fmt.Errorf("%w: choose workspace_id or all_workspaces=true", execution.ErrValidation),
		)
		return execution.Scope{}, false
	}
	ids, err = parseBreadthWorkspaceIDs(c, ids, true, h.Workspaces)
	if err == nil && all {
		ids, err = defaultActiveWorkspaceIDs(c.Request.Context(), h.Workspaces, ids)
	}
	if err != nil {
		h.respondLoopExecutionError(c, fmt.Errorf("%w: %v", execution.ErrValidation, err))
		return execution.Scope{}, false
	}
	return execution.Scope{ReadScope: resolved.Scope, AllWorkspaces: true, WorkspaceIDs: ids}, true
}
