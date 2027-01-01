package core

import (
	"context"
	"errors"
	"net/http"

	"github.com/compozy/compozy/internal/agentimport"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/automation/model"
	"github.com/gin-gonic/gin"
)

func RegisterAgentImportRoutes(api gin.IRouter, h *BaseHandlers, guards ...gin.HandlerFunc) {
	group := api.Group("/agent-imports", func(c *gin.Context) {
		if !projectOperator(c) {
			c.AbortWithStatusJSON(
				http.StatusForbidden,
				contract.ErrorPayload{Code: personOnlyErrorCode, Error: personOnlyErrorCode},
			)
			return
		}
		if h.AgentImports == nil {
			c.Abort()
			importError(c, agentimport.ErrUnavailable, nil)
		}
	})
	group.GET("/sources", h.listAgentImportSources)
	writes := group.Group("", guards...)
	writes.POST("/plans", h.planAgentImport)
	writes.POST("/plans/:id/apply", h.applyAgentImport)
}

func (h *BaseHandlers) listAgentImportSources(c *gin.Context) {
	if _, err := h.resolveProfileMutationScope(c); err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	sources, err := h.AgentImports.Sources(c.Request.Context())
	if err != nil {
		importError(c, err, nil)
		return
	}
	c.JSON(http.StatusOK, contract.AgentImportSources(sources))
}

func (h *BaseHandlers) planAgentImport(c *gin.Context) {
	scope, err := h.resolveProfileMutationScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	var req contract.PlanAgentImportRequest
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	if decodeStrictJSONBody(c, &req) != nil {
		importError(c, agentimport.ErrInvalid, nil)
		return
	}
	plan, err := h.AgentImports.Preview(c.Request.Context(), scope.ProfileID, agentimport.PlanRequest(req))
	if err != nil {
		importError(c, err, nil)
		return
	}
	c.JSON(http.StatusOK, contract.AgentImportPlan(plan))
}

func (h *BaseHandlers) applyAgentImport(c *gin.Context) {
	scope, err := h.resolveProfileMutationScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	var req contract.ApplyAgentImportRequest
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 512<<10)
	if decodeStrictJSONBody(c, &req) != nil {
		importError(c, agentimport.ErrInvalid, nil)
		return
	}
	result, plan, err := h.AgentImports.Apply(c.Request.Context(), scope.ProfileID, c.Param("id"),
		agentimport.ApplyRequest(req), h.createImportedJob, h.AgentDefinitionSync)
	if err != nil {
		importError(c, err, plan)
		return
	}
	c.JSON(http.StatusOK, contract.AgentImportResult(result))
}

func importError(c *gin.Context, err error, plan *agentimport.ImportPlan) {
	status, code := http.StatusServiceUnavailable, agentimport.ErrUnavailable.Error()
	switch {
	case errors.Is(err, agentimport.ErrInvalid):
		status, code = http.StatusBadRequest, agentimport.ErrInvalid.Error()
	case errors.Is(err, agentimport.ErrExpired):
		status, code = http.StatusNotFound, agentimport.ErrExpired.Error()
	case errors.Is(err, agentimport.ErrConflict), errors.Is(err, agentimport.ErrChanged):
		code = agentimport.ErrConflict.Error()
		if plan != nil {
			code = agentimport.ErrChanged.Error()
		}
		c.JSON(
			http.StatusConflict,
			contract.AgentImportConflict{Code: code, Error: code, Plan: (*contract.AgentImportPlan)(plan)},
		)
		return
	}
	c.JSON(status, contract.ErrorPayload{Code: code, Error: code})
}

func (h *BaseHandlers) createImportedJob(ctx context.Context, job *model.Job) error {
	if h.Automation == nil {
		return agentimport.ErrUnavailable
	}
	_, err := h.Automation.CreateJob(ctx, *job)
	return err
}
