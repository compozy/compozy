package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/account"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/api/ginutil"
	automationpkg "github.com/compozy/compozy/internal/automation"
	"github.com/compozy/compozy/internal/ingress"
	"github.com/gin-gonic/gin"
)

// ListAutomationTriggers returns the filtered automation trigger list.
func (h *BaseHandlers) ListAutomationTriggers(c *gin.Context) {
	if all, err := ParseOptionalBool(c.Query("all_workspaces")); err == nil && all && !h.requireAggregateSurface(c) {
		return
	}
	manager, ok := h.requireAutomationManager(c)
	if !ok {
		return
	}
	projectionCtx, ok := h.requireIngressReadContext(c, "automation.triggers.list")
	if !ok {
		return
	}

	readScope, err := h.resolveProfileReadScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	query, err := ParseAutomationTriggerListQuery(c, readScope, h.Workspaces)
	if err != nil {
		if _, ok := err.(*workspaceBreadthError); ok {
			h.respondAggregateBreadthError(c, err)
		} else {
			h.respondError(c, http.StatusBadRequest, NewAutomationValidationError(err))
		}
		return
	}

	page, err := manager.ListTriggers(c.Request.Context(), query)
	if err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}
	payloads, err := h.triggerPayloads(projectionCtx, page.Triggers)
	if err != nil {
		h.respondIngressError(c, err)
		return
	}
	ids := make([]string, len(page.Triggers))
	for i, item := range page.Triggers {
		ids[i] = item.ID
	}
	latest, err := manager.LatestRunsByOwner(c.Request.Context(), automationpkg.RunOwnerTrigger, ids)
	if err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}
	for i := range payloads {
		if run, ok := latest[payloads[i].ID]; ok {
			payloads[i].LastRun = AutomationLastRunPayloadFromRun(run)
		}
	}
	if err := h.decorateAutomationTriggerOwners(c.Request.Context(), payloads); err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}

	c.JSON(http.StatusOK, contract.TriggersResponse{
		Triggers: payloads,
		Page: contract.CountedCursorPagePayload{
			NextCursor: page.NextCursor,
			HasMore:    page.HasMore,
			Total:      page.Total,
			Limit:      page.Limit,
		},
	})
}

// CreateAutomationTrigger stores a new dynamic automation trigger definition.
func (h *BaseHandlers) CreateAutomationTrigger(c *gin.Context) {
	manager, ok := h.requireAutomationManager(c)
	if !ok {
		return
	}
	mutationScope, err := h.resolveProfileMutationScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}

	var req contract.CreateTriggerRequest
	if err := decodeStrictJSONBody(c, &req); err != nil {
		h.respondError(
			c,
			http.StatusBadRequest,
			NewAutomationValidationError(
				fmt.Errorf("%s: decode automation trigger create request: %w", h.transportName(), err),
			),
		)
		return
	}

	trigger := triggerFromCreateRequest(req)
	trigger.ProfileID = mutationScope.ProfileID
	webhookSecret := webhookSecretWriteFromCreateRequest(req)
	validationTrigger := trigger
	if strings.TrimSpace(validationTrigger.WebhookSecretRef) == "" && webhookSecret.Value != nil {
		validationTrigger.WebhookSecretRef = "vault:automation/triggers/create-validation/webhook-secret"
	}
	if err := validationTrigger.Validate("trigger"); err != nil {
		h.respondError(c, http.StatusBadRequest, NewAutomationValidationError(err))
		return
	}
	if err := automationpkg.ValidateTriggerAgentName(validationTrigger, "trigger"); err != nil {
		h.respondError(c, http.StatusBadRequest, NewAutomationValidationError(err))
		return
	}
	projectionCtx, ok := h.requireIngressReadContextForWorkspace(
		c,
		"automation.triggers.create",
		trigger.WorkspaceID,
	)
	if !ok {
		return
	}
	created, err := manager.CreateTrigger(c.Request.Context(), trigger, webhookSecret)
	if err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}

	payload := h.triggerPayloadBestEffort(projectionCtx, created, "automation.triggers.create")
	if err := h.decorateAutomationTriggerOwner(c.Request.Context(), &payload); err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}
	c.JSON(http.StatusCreated, contract.TriggerResponse{Trigger: payload})
}

// GetAutomationTrigger returns one automation trigger by id.
func (h *BaseHandlers) GetAutomationTrigger(c *gin.Context) {
	manager, ok := h.requireAutomationManager(c)
	if !ok {
		return
	}
	projectionCtx, ok := h.requireIngressReadContext(c, "automation.triggers.get")
	if !ok {
		return
	}

	readScope, err := h.resolveProfileReadScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	trigger, err := manager.GetTrigger(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}
	if !readScope.Matches(trigger.ProfileID) {
		h.respondError(c, http.StatusNotFound, automationpkg.ErrTriggerNotFound)
		return
	}
	payload, err := h.triggerPayload(projectionCtx, trigger)
	if err != nil {
		h.respondIngressError(c, err)
		return
	}
	latest, err := manager.LatestRunsByOwner(c.Request.Context(), automationpkg.RunOwnerTrigger, []string{trigger.ID})
	if err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}
	if run, ok := latest[trigger.ID]; ok {
		payload.LastRun = AutomationLastRunPayloadFromRun(run)
	}
	if err := h.decorateAutomationTriggerOwner(c.Request.Context(), &payload); err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}
	c.JSON(http.StatusOK, contract.TriggerResponse{Trigger: payload})
}

// UpdateAutomationTrigger patches one automation trigger definition.
func (h *BaseHandlers) UpdateAutomationTrigger(c *gin.Context) {
	manager, ok := h.requireAutomationManager(c)
	if !ok {
		return
	}
	mutationScope, err := h.resolveProfileMutationScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}

	var req contract.UpdateTriggerRequest
	if err := decodeStrictJSONBody(c, &req); err != nil {
		h.respondError(
			c,
			http.StatusBadRequest,
			NewAutomationValidationError(
				fmt.Errorf("%s: decode automation trigger update request: %w", h.transportName(), err),
			),
		)
		return
	}
	if !req.HasChanges() {
		h.respondError(
			c,
			http.StatusBadRequest,
			NewAutomationValidationError(errors.New("automation trigger update must include at least one field")),
		)
		return
	}

	current, err := manager.GetTrigger(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}
	if !mutationScope.Matches(current.ProfileID) {
		h.respondError(c, http.StatusNotFound, automationpkg.ErrTriggerNotFound)
		return
	}
	projectionCtx, ok := h.requireIngressReadContextForWorkspace(
		c,
		"automation.triggers.update",
		current.WorkspaceID,
	)
	if !ok {
		return
	}

	var updated automationpkg.Trigger
	switch current.Source {
	case automationpkg.JobSourceConfig, automationpkg.JobSourcePackage:
		if err := validateManagedTriggerUpdate(req); err != nil {
			h.respondError(c, http.StatusBadRequest, NewAutomationValidationError(err))
			return
		}
		updated, err = manager.SetTriggerEnabled(c.Request.Context(), current.ID, *req.Enabled)
	default:
		next, patchErr := applyTriggerPatch(current, req)
		if patchErr != nil {
			h.respondError(c, http.StatusBadRequest, NewAutomationValidationError(patchErr))
			return
		}
		if err := automationpkg.ValidateTriggerAgentName(next, "trigger"); err != nil {
			h.respondError(c, http.StatusBadRequest, NewAutomationValidationError(err))
			return
		}
		webhookSecret := webhookSecretWriteFromUpdateRequest(req)
		updated, err = manager.UpdateTrigger(c.Request.Context(), next, webhookSecret)
	}
	if err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}

	payload := h.triggerPayloadBestEffort(projectionCtx, updated, "automation.triggers.update")
	if err := h.decorateAutomationTriggerOwner(c.Request.Context(), &payload); err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}
	c.JSON(http.StatusOK, contract.TriggerResponse{Trigger: payload})
}

// DeleteAutomationTrigger removes one dynamic automation trigger definition.
func (h *BaseHandlers) DeleteAutomationTrigger(c *gin.Context) {
	manager, ok := h.requireAutomationManager(c)
	if !ok {
		return
	}
	mutationScope, err := h.resolveProfileMutationScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}

	current, err := manager.GetTrigger(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}
	if !mutationScope.Matches(current.ProfileID) {
		h.respondError(c, http.StatusNotFound, automationpkg.ErrTriggerNotFound)
		return
	}
	if _, ok := h.requireIngressReadContextForWorkspace(
		c,
		"automation.triggers.delete",
		current.WorkspaceID,
	); !ok {
		return
	}
	if current.Source != automationpkg.JobSourceDynamic {
		h.respondError(
			c,
			http.StatusBadRequest,
			NewAutomationValidationError(errors.New("managed automation triggers cannot be deleted")),
		)
		return
	}

	if err := manager.DeleteTrigger(c.Request.Context(), current.ID); err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}
	c.Status(http.StatusNoContent)
}

// AutomationTriggerRuns returns run history for one automation trigger.
func (h *BaseHandlers) AutomationTriggerRuns(c *gin.Context) {
	manager, ok := h.requireAutomationManager(c)
	if !ok {
		return
	}

	readScope, err := h.resolveProfileReadScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	trigger, err := manager.GetTrigger(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}
	if !readScope.Matches(trigger.ProfileID) {
		h.respondError(c, http.StatusNotFound, automationpkg.ErrTriggerNotFound)
		return
	}

	query, err := ParseAutomationRunQuery(c, h.Workspaces)
	if err != nil {
		if _, ok := err.(*workspaceBreadthError); ok {
			h.respondAggregateBreadthError(c, err)
		} else {
			h.respondError(c, http.StatusBadRequest, NewAutomationValidationError(err))
		}
		return
	}
	query.JobID = ""
	query.TriggerID = trigger.ID
	query.ReadScope = readScope

	h.respondAutomationRuns(c, query)
}

// DeliverGlobalWebhook handles external webhook delivery for global triggers.
func (h *BaseHandlers) DeliverGlobalWebhook(c *gin.Context) {
	h.deliverWebhook(c, automationpkg.AutomationScopeGlobal, nil)
}

// DeliverWorkspaceWebhook handles external webhook delivery for workspace-scoped triggers.
func (h *BaseHandlers) DeliverWorkspaceWebhook(c *gin.Context) {
	h.deliverWebhook(c, automationpkg.AutomationScopeWorkspace, nil)
}

func (h *BaseHandlers) RemoteWebhookHandler(
	scope automationpkg.Scope, admit func(context.Context, automationpkg.Trigger) error,
) gin.HandlerFunc {
	return func(c *gin.Context) { h.deliverWebhook(c, scope, admit) }
}

func (h *BaseHandlers) deliverWebhook(
	c *gin.Context, scope automationpkg.Scope, admit func(context.Context, automationpkg.Trigger) error,
) {
	if h.Account != nil && h.Account.AdmitNewWork() != nil {
		refuseSignedOutWebhook(c)
		return
	}
	manager, ok := h.requireAutomationManager(c)
	if !ok {
		return
	}

	request, err := webhookRequestFromHTTP(c, scope)
	if err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}

	request.Admit = admit
	result, err := manager.HandleWebhook(c.Request.Context(), request)
	if err != nil {
		switch {
		case errors.Is(err, account.ErrSignInRequired):
			refuseSignedOutWebhook(c)
		case errors.Is(err, ingress.ErrUnavailable):
			c.JSON(FailureStatus(c, http.StatusServiceUnavailable, err), contract.ErrorPayload{
				Error: "Webhook ingress is unavailable.", Code: ingress.ErrUnavailable.Error(), Retryable: true,
			})
		case errors.Is(err, ingress.ErrNotConfirmed):
			c.JSON(http.StatusConflict, contract.ErrorPayload{
				Error: "Confirm this webhook's current endpoint before accepting deliveries.",
				Code:  ingress.ErrNotConfirmed.Error(),
			})
		default:
			h.respondError(c, StatusForAutomationError(err), err)
		}
		return
	}
	c.JSON(http.StatusOK, contract.WebhookDeliveryResponse{Result: WebhookDeliveryPayloadFromResult(result)})
}

func refuseSignedOutWebhook(c *gin.Context) {
	ginutil.ExpectFailure(c)
	c.Header("Retry-After", "60")
	c.JSON(FailureStatus(c, http.StatusServiceUnavailable, account.ErrSignInRequired), contract.ErrorPayload{
		Error: account.ErrSignInRequired.Message, Code: account.ErrSignInRequired.Code, Retryable: true,
	})
}

func (h *BaseHandlers) requireAutomationManager(c *gin.Context) (AutomationManager, bool) {
	if h.Automation == nil {
		h.respondError(
			c,
			http.StatusServiceUnavailable,
			fmt.Errorf("%s: automation manager is not configured", h.transportName()),
		)
		return nil, false
	}
	return h.Automation, true
}

func (h *BaseHandlers) automationHealth(ctx context.Context) (contract.AutomationHealthPayload, error) {
	if h.Automation == nil {
		return contract.AutomationHealthPayload{
			Enabled:          false,
			Jobs:             contract.AutomationResourceStatusPayload{},
			Triggers:         contract.AutomationResourceStatusPayload{},
			SchedulerRunning: false,
		}, nil
	}

	status, err := h.Automation.Status(ctx)
	if err != nil {
		return contract.AutomationHealthPayload{}, err
	}
	return AutomationHealthPayloadFromStatus(h.Config.Automation.Enabled, status), nil
}
