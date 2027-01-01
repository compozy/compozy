package core

import (
	"context"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/agentidentity"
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
	if !automationpkg.NeedsPrecheckApproval(check) || projectOperator(c) {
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
	if _, err := h.automationCheckOwner(c, manager, scope, id, ""); err != nil {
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
	scope, err := h.resolveProfileReadScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	templates, err := manager.TriggerTemplates(
		automationpkg.WithTemplateScope(c.Request.Context(), scope.ProfileID, ""),
	)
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
	if _, err := h.automationCheckOwner(c, manager, scope, jobID, triggerID); err != nil {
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
			Code: personOnlyErrorCode, Error: "Only the operator can run a discarded event.",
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
		h.respondDiscardedReplayError(c, err)
		return
	}
	profileID, err := h.automationCheckOwner(c, manager, scope, event.JobID, event.TriggerID)
	if err != nil {
		h.respondDiscardedReplayError(c, err)
		return
	}
	run, err := manager.ReplayDiscardedEvent(ctx, event.ID)
	if err != nil {
		h.respondDiscardedReplayError(c, err)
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

func (h *BaseHandlers) automationCheckOwner(c *gin.Context, manager AutomationManager, scope profilepkg.ReadScope,
	jobID, triggerID string) (string, error) {
	ctx := c.Request.Context()
	if (jobID == "") == (triggerID == "") {
		return "", automationpkg.ErrDiscardedEventNotFound
	}
	if jobID != "" {
		job, err := manager.GetJob(ctx, jobID)
		if err != nil {
			return "", err
		}
		if !scope.Matches(job.ProfileID) || !h.canReadAutomationSource(c, job.WorkspaceID, job.ProfileID) {
			return "", automationpkg.ErrJobNotFound
		}
		return job.ProfileID, nil
	}
	trigger, err := manager.GetTrigger(ctx, triggerID)
	if err != nil {
		return "", err
	}
	if !scope.Matches(trigger.ProfileID) || !h.canReadAutomationSource(c, trigger.WorkspaceID, trigger.ProfileID) {
		return "", automationpkg.ErrTriggerNotFound
	}
	return trigger.ProfileID, nil
}

// Check the saved owner's workspace even when the caller supplies only an ID.
func (h *BaseHandlers) canReadAutomationSource(c *gin.Context, workspaceID, profileID string) bool {
	credentials := agentCallerCredentialsFromRequest(c)
	if shell := strings.TrimSpace(c.GetHeader(agentidentity.HeaderShellSession)); shell != "" &&
		shell != strings.TrimSpace(credentials.SessionID) {
		return false
	}
	if !hasAgentCallerIdentityCredentials(credentials) {
		return true
	}
	ctx := c.Request.Context()
	caller, err := h.resolveAgentCaller(ctx, credentials, "automation.read")
	if err != nil {
		return false
	}
	if caller.Session.WorkspaceID == workspaceID && caller.Session.ProfileID == profileID {
		return true
	}
	req := workspaceAccessRequestForCaller(caller, workspaceID)
	req.Target.ProfileID = profileID
	req.ReadOnly = true
	return agentidentity.ValidateWorkspaceAccess(ctx, h.WorkspaceAccess, req) == nil
}

// A foreign event must have the same response as a missing event.
func (h *BaseHandlers) respondDiscardedReplayError(c *gin.Context, err error) {
	status := StatusForAutomationError(err)
	if status == http.StatusNotFound {
		err = automationpkg.ErrDiscardedEventNotFound
	}
	h.respondError(c, status, err)
}
