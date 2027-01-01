package core

import (
	"cmp"
	"errors"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/automation/model"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/firsttask"
	"github.com/compozy/compozy/internal/providerexec"
	"github.com/gin-gonic/gin"
)

func RegisterFirstTaskRoutes(api gin.IRouter, h *BaseHandlers, guards ...gin.HandlerFunc) {
	group := api.Group("/first-tasks", h.firstTaskOperator)
	group.GET("", h.listFirstTasks)
	group.GET("/runs/:id", h.getFirstTask)
	writes := group.Group("", guards...)
	writes.POST("/runs", h.startFirstTask)
	writes.POST("/runs/:id/cancel", h.cancelFirstTask)
	writes.POST("/runs/:id/routine", h.firstTaskRoutine)
}

func (h *BaseHandlers) firstTaskOperator(c *gin.Context) {
	if !projectOperator(c) {
		c.AbortWithStatusJSON(http.StatusForbidden, contract.ErrorPayload{Code: "person_only", Error: "person_only"})
		return
	}
	if h.FirstTasks == nil || h.Workspaces == nil {
		c.AbortWithStatusJSON(http.StatusServiceUnavailable, contract.ErrorPayload{Code: "first_task_unavailable", Error: "first_task_unavailable"})
	}
}

func (h *BaseHandlers) firstTaskScope(c *gin.Context, ref string) (*firsttask.Scope, bool) {
	if strings.TrimSpace(ref) == "" {
		firstTaskError(c, firsttask.ErrInvalid)
		return nil, false
	}
	ws, err := h.Workspaces.Get(c.Request.Context(), ref)
	if err != nil || ws.ArchivedAt != nil {
		firstTaskError(c, firsttask.ErrNotFound)
		return nil, false
	}
	selected, err := h.resolveProfileMutationSelectionForWorkspace(c, ws.ID)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return nil, false
	}
	return &firsttask.Scope{Profile: selected.Scope.ProfileID, Workspace: ws.ID, Root: ws.RootDir,
		Agent: config.ResolvedAgent{Name: cmp.Or(ws.DefaultAgent, h.Config.Defaults.Agent, config.DefaultAgentName)}}, true
}

func (h *BaseHandlers) firstTaskRuntime(c *gin.Context, scope *firsttask.Scope, provider string) bool {
	agent, err := h.Config.ResolveSessionAgent(config.AgentDef{Name: "first-task", Permissions: string(config.PermissionModeDenyAll),
		Prompt: "Use only the supplied input."}, provider)
	if err != nil || agent.Model == "" {
		firstTaskError(c, firsttask.ErrUnsupported)
		return false
	}
	scope.Agent = agent
	return true
}

func (h *BaseHandlers) listFirstTasks(c *gin.Context) {
	scope, ok := h.firstTaskScope(c, c.Query("workspace"))
	if !ok || !h.firstTaskRuntime(c, scope, c.Query("provider")) {
		return
	}
	catalog := firsttask.Preview(c.Request.Context(), scope, c.Query("locale"))
	c.JSON(http.StatusOK, contract.FirstTaskCatalog(catalog))
}

func (h *BaseHandlers) startFirstTask(c *gin.Context) {
	var req contract.StartFirstTaskRequest
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 256<<10)
	if err := decodeStrictJSONBody(c, &req); err != nil {
		firstTaskError(c, firsttask.ErrInvalid)
		return
	}
	scope, ok := h.firstTaskScope(c, req.Workspace)
	if !ok || !h.firstTaskRuntime(c, scope, req.Provider) {
		return
	}
	if !providerexec.IsClaudeAgentBridge(scope.Agent.Command) {
		firstTaskError(c, firsttask.ErrUnsupported)
		return
	}
	run, err := h.FirstTasks.Start(c.Request.Context(), scope, (*firsttask.StartRequest)(&req))
	if errors.Is(err, firsttask.ErrActive) && run.ID != "" {
		c.JSON(http.StatusConflict, contract.ErrorPayload{Code: firsttask.ErrActive.Error(), Error: firsttask.ErrActive.Error(),
			Details: map[string]string{"run_id": run.ID}})
		return
	}
	if err != nil {
		firstTaskError(c, err)
		return
	}
	c.JSON(http.StatusAccepted, contract.FirstTaskRun(run))
}

func (h *BaseHandlers) getFirstTask(c *gin.Context) {
	scope, ok := h.firstTaskScope(c, c.Query("workspace"))
	if !ok {
		return
	}
	run, err := h.FirstTasks.Store.Get(c.Request.Context(), scope.Profile, scope.Workspace, c.Param("id"))
	if err != nil {
		firstTaskError(c, err)
		return
	}
	c.JSON(http.StatusOK, contract.FirstTaskRun(run))
}

func (h *BaseHandlers) cancelFirstTask(c *gin.Context) {
	scope, ok := h.firstTaskScope(c, c.Query("workspace"))
	if !ok {
		return
	}
	run, err := h.FirstTasks.Cancel(c.Request.Context(), scope.Profile, scope.Workspace, c.Param("id"))
	if err != nil {
		firstTaskError(c, err)
		return
	}
	c.JSON(http.StatusOK, contract.FirstTaskRun(run))
}

func (h *BaseHandlers) firstTaskRoutine(c *gin.Context) {
	scope, ok := h.firstTaskScope(c, c.Query("workspace"))
	if !ok {
		return
	}
	if !h.Config.Automation.Enabled {
		firstTaskError(c, firsttask.ErrUnavailable)
		return
	}
	suggestion, err := h.FirstTasks.Routine(c.Request.Context(), scope.Profile, scope.Workspace, c.Param("id"),
		scope.Agent.Name, c.Query("locale"), h.Config.Automation.Suggestions.PendingCap)
	if err != nil {
		firstTaskError(c, err)
		return
	}
	c.JSON(http.StatusOK, contract.AutomationSuggestionResponse{Suggestion: AutomationSuggestionPayloadFromSuggestion(&suggestion)})
}

func firstTaskError(c *gin.Context, err error) {
	code, status := firsttask.ErrUnavailable.Error(), http.StatusServiceUnavailable
	switch {
	case errors.Is(err, firsttask.ErrInvalid):
		code, status = firsttask.ErrInvalid.Error(), http.StatusBadRequest
	case errors.Is(err, firsttask.ErrNotFound):
		code, status = firsttask.ErrNotFound.Error(), http.StatusNotFound
	case errors.Is(err, firsttask.ErrUnsupported):
		code, status = firsttask.ErrUnsupported.Error(), http.StatusUnprocessableEntity
	case errors.Is(err, firsttask.ErrActive):
		code, status = firsttask.ErrActive.Error(), http.StatusConflict
	case errors.Is(err, firsttask.ErrPreview):
		code, status = firsttask.ErrPreview.Error(), http.StatusConflict
	case errors.Is(err, model.ErrSuggestionPendingCap):
		code, status = "suggestion_pending_cap", http.StatusConflict
	}
	c.JSON(status, contract.ErrorPayload{Code: code, Error: code})
}
