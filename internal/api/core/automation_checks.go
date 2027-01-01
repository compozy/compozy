package core

import (
	"context"
	"net/http"

	"github.com/compozy/compozy/internal/api/contract"
	automationpkg "github.com/compozy/compozy/internal/automation"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/gin-gonic/gin"
)

type AutomationChecks interface {
	TestPrecheck(ctx context.Context, jobID string) (automationpkg.PrecheckTestResult, error)
	TriggerTemplates(ctx context.Context) ([]automationpkg.TriggerTemplate, error)
	ListDiscardedEvents(ctx context.Context, jobID, triggerID string) ([]automationpkg.DiscardedEvent, error)
	GetDiscardedEvent(ctx context.Context, id string) (automationpkg.DiscardedEvent, error)
	ReplayDiscardedEvent(ctx context.Context, id string) (automationpkg.Run, error)
}

func allowAutomationPrecheck(c *gin.Context, check *automationpkg.Precheck) bool {
	if !contract.PrecheckNeedsOperator(check) || projectOperator(c) {
		return true
	}
	c.JSON(http.StatusForbidden, contract.ErrorPayload{
		Code: "precheck_not_approved", Error: "Only the operator can save this precheck.",
	})
	return false
}

func (h *BaseHandlers) TestAutomationPrecheck(c *gin.Context) {
	manager, ok := h.requireAutomationManager(c)
	if !ok {
		return
	}
	scope, err := h.resolveProfileMutationScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	id := c.Param("id")
	if _, err := automationCheckOwner(c.Request.Context(), manager, scope, id, ""); err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}
	result, err := manager.TestPrecheck(c.Request.Context(), id)
	if err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}
	c.JSON(http.StatusOK, contract.AutomationPrecheckPayload(result))
}

func (h *BaseHandlers) ListAutomationTriggerTemplates(c *gin.Context) {
	manager, ok := h.requireAutomationManager(c)
	if !ok {
		return
	}
	if _, err := h.resolveProfileReadScope(c); err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	templates, err := manager.TriggerTemplates(c.Request.Context())
	if err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}
	c.JSON(http.StatusOK, contract.AutomationTemplatePayloads(templates))
}

func (h *BaseHandlers) ListAutomationJobDiscardedEvents(c *gin.Context) {
	h.listAutomationDiscardedEvents(c, c.Param("id"), "")
}

func (h *BaseHandlers) ListAutomationTriggerDiscardedEvents(c *gin.Context) {
	h.listAutomationDiscardedEvents(c, "", c.Param("id"))
}

func (h *BaseHandlers) listAutomationDiscardedEvents(c *gin.Context, jobID, triggerID string) {
	manager, ok := h.requireAutomationManager(c)
	if !ok {
		return
	}
	scope, err := h.resolveProfileReadScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	ctx := c.Request.Context()
	if _, err := automationCheckOwner(ctx, manager, scope, jobID, triggerID); err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}
	events, err := manager.ListDiscardedEvents(ctx, jobID, triggerID)
	if err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}
	c.JSON(http.StatusOK, contract.AutomationDiscardedPayloads(events))
}

func (h *BaseHandlers) ReplayAutomationDiscardedEvent(c *gin.Context) {
	if !projectOperator(c) {
		c.JSON(http.StatusForbidden, contract.ErrorPayload{
			Code: operatorScopeDeniedCode, Error: "Only the operator can run a discarded event.",
		})
		return
	}
	manager, ok := h.requireAutomationManager(c)
	if !ok {
		return
	}
	scope, err := h.resolveProfileMutationScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	ctx := c.Request.Context()
	event, err := manager.GetDiscardedEvent(ctx, c.Param("event_id"))
	if err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}
	profileID, err := automationCheckOwner(ctx, manager, scope, event.JobID, event.TriggerID)
	if err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}
	run, err := manager.ReplayDiscardedEvent(ctx, event.ID)
	if err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}
	run.ProfileID = profileID
	payload := RunPayloadFromRun(run)
	if err := h.decorateAutomationRunOwner(ctx, &payload); err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}
	c.JSON(http.StatusOK, contract.RunResponse{Run: payload})
}

func automationCheckOwner(ctx context.Context, manager AutomationManager, scope profilepkg.ReadScope,
	jobID, triggerID string) (string, error) {
	if (jobID == "") == (triggerID == "") {
		return "", automationpkg.ErrDiscardedEventNotFound
	}
	if jobID != "" {
		job, err := manager.GetJob(ctx, jobID)
		if err != nil {
			return "", err
		}
		if !scope.Matches(job.ProfileID) {
			return "", automationpkg.ErrJobNotFound
		}
		return job.ProfileID, nil
	}
	trigger, err := manager.GetTrigger(ctx, triggerID)
	if err != nil {
		return "", err
	}
	if !scope.Matches(trigger.ProfileID) {
		return "", automationpkg.ErrTriggerNotFound
	}
	return trigger.ProfileID, nil
}
