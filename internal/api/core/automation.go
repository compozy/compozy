package core

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/api/contract"
	automationpkg "github.com/compozy/compozy/internal/automation"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/session"
	"github.com/gin-gonic/gin"
)

const (
	// WebhookTimestampHeader is the required HTTP header that carries the
	// signed webhook timestamp.
	WebhookTimestampHeader = "X-Compozy-Webhook-Timestamp"
	// WebhookSignatureHeader is the required HTTP header that carries the HMAC
	// signature for webhook delivery.
	WebhookSignatureHeader = "X-Compozy-Webhook-Signature"
	// WebhookDeliveryIDHeader identifies one webhook delivery so replayed
	// requests can be rejected inside the trigger engine.
	WebhookDeliveryIDHeader = "X-Compozy-Webhook-Delivery-ID"

	maxWebhookPayloadSize = 1 << 20
	// webhookPayloadReadTimeout bounds a slow sender on every listener.
	webhookPayloadReadTimeout = 30 * time.Second
)

// ListAutomationJobs returns the filtered automation job list.
func (h *BaseHandlers) ListAutomationJobs(c *gin.Context) {
	if all, err := ParseOptionalBool(c.Query("all_workspaces")); err == nil && all && !h.requireAggregateSurface(c) {
		return
	}
	manager, ok := h.requireAutomationManager(c)
	if !ok {
		return
	}

	readScope, err := h.resolveProfileReadScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	query, err := ParseAutomationJobListQuery(c, readScope, h.Workspaces)
	if err != nil {
		if _, ok := err.(*workspaceBreadthError); ok {
			h.respondAggregateBreadthError(c, err)
		} else {
			h.respondError(c, http.StatusBadRequest, NewAutomationValidationError(err))
		}
		return
	}

	page, err := manager.ListJobs(c.Request.Context(), query)
	if err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}

	schedulerStateByID, err := h.automationSchedulerStateByJobID(c.Request.Context(), manager)
	if err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}

	ids := make([]string, len(page.Jobs))
	for i, item := range page.Jobs {
		ids[i] = item.ID
	}
	latest, err := manager.LatestRunsByOwner(c.Request.Context(), automationpkg.RunOwnerJob, ids)
	if err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}
	jobPayloads := JobPayloadsFromJobs(page.Jobs, schedulerStateByID)
	for i := range jobPayloads {
		if run, ok := latest[jobPayloads[i].ID]; ok {
			jobPayloads[i].LastRun = AutomationLastRunPayloadFromRun(run)
		}
	}
	if err := h.decorateAutomationJobOwners(c.Request.Context(), jobPayloads); err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}
	c.JSON(http.StatusOK, contract.JobsResponse{
		Jobs: jobPayloads,
		Page: contract.CountedCursorPagePayload{
			NextCursor: page.NextCursor,
			HasMore:    page.HasMore,
			Total:      page.Total,
			Limit:      page.Limit,
		},
	})
}

// A managed shell cannot author a schedule as a person. Remote agents use
// the tool route, which verifies their source identity and grant ceiling.
func (h *BaseHandlers) resolveAutomationAuthorScope(c *gin.Context) (profilepkg.ReadScope, error) {
	if session.ActingRemoteCaller(c.Request.Context()) != nil {
		return profilepkg.ReadScope{}, agentidentity.ErrIdentityUnauthorized
	}
	if shell := strings.TrimSpace(c.GetHeader(agentidentity.HeaderShellSession)); shell != "" {
		credentials := agentCallerCredentialsFromRequest(c)
		if strings.TrimSpace(credentials.SessionID) == "" || strings.TrimSpace(credentials.AgentName) == "" {
			return profilepkg.ReadScope{}, agentidentity.ErrIdentityRequired
		}
		if shell != strings.TrimSpace(credentials.SessionID) {
			return profilepkg.ReadScope{}, agentidentity.ErrIdentityMismatch
		}
	}
	return h.resolveProfileMutationScope(c)
}

// CreateAutomationJob stores a new dynamic automation job.
func (h *BaseHandlers) CreateAutomationJob(c *gin.Context) {
	manager, ok := h.requireAutomationManager(c)
	if !ok {
		return
	}
	mutationScope, err := h.resolveAutomationAuthorScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}

	var req contract.CreateJobRequest
	if err := decodeRequiredReadBody(c, &req); err != nil {
		if errors.Is(err, automationpkg.ErrInvalidRequiredRead) {
			h.respondError(c, http.StatusUnprocessableEntity, automationpkg.ErrInvalidRequiredRead)
			return
		}
		if _, ok := errors.AsType[*time.ParseError](err); ok {
			h.respondError(c, http.StatusUnprocessableEntity, automationpkg.ErrInvalidExpiresAt)
			return
		}
		h.respondError(
			c,
			http.StatusBadRequest,
			NewAutomationValidationError(
				fmt.Errorf("%s: decode automation job create request: %w", h.transportName(), err),
			),
		)
		return
	}

	if !allowAutomationPrecheck(c, req.Precheck) {
		return
	}
	job := contract.AutomationJobFromCreateRequest(req)
	job.ProfileID = mutationScope.ProfileID
	if err := job.Validate("job"); err != nil {
		err = NewAutomationValidationError(err)
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}
	if err := automationpkg.ValidateJobAgentName(job, "job"); err != nil {
		h.respondError(c, http.StatusBadRequest, NewAutomationValidationError(err))
		return
	}

	created, err := manager.CreateJob(c.Request.Context(), job)
	if err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}

	schedulerStateByID := h.automationSchedulerStateByJobIDBestEffort(c.Request.Context(), manager, "create_job")
	created = automationpkg.WithDeliveryDefault(job, created)

	payload := JobPayloadFromJob(
		created,
		schedulerNextRunFromMap(schedulerStateByID, created.ID),
		schedulerStatePointerFromMap(schedulerStateByID, created.ID),
	)
	if err := h.decorateAutomationJobOwner(c.Request.Context(), &payload); err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}
	c.JSON(http.StatusCreated, contract.JobResponse{Job: payload})
}

// GetAutomationJob returns one automation job by id.
func (h *BaseHandlers) GetAutomationJob(c *gin.Context) {
	manager, ok := h.requireAutomationManager(c)
	if !ok {
		return
	}

	readScope, err := h.resolveProfileReadScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	job, err := manager.GetJob(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}
	if !readScope.Matches(job.ProfileID) {
		h.respondError(c, http.StatusNotFound, automationpkg.ErrJobNotFound)
		return
	}

	schedulerStateByID, err := h.automationSchedulerStateByJobID(c.Request.Context(), manager)
	if err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}

	payload := JobPayloadFromJob(
		job,
		schedulerNextRunFromMap(schedulerStateByID, job.ID),
		schedulerStatePointerFromMap(schedulerStateByID, job.ID),
	)
	latest, err := manager.LatestRunsByOwner(c.Request.Context(), automationpkg.RunOwnerJob, []string{job.ID})
	if err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}
	if run, ok := latest[job.ID]; ok {
		payload.LastRun = AutomationLastRunPayloadFromRun(run)
	}
	if err := h.decorateAutomationJobOwner(c.Request.Context(), &payload); err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}
	c.JSON(http.StatusOK, contract.JobResponse{Job: payload})
}

// UpdateAutomationJob patches one automation job definition.
func (h *BaseHandlers) UpdateAutomationJob(c *gin.Context) {
	manager, ok := h.requireAutomationManager(c)
	if !ok {
		return
	}
	mutationScope, err := h.resolveAutomationAuthorScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}

	var req contract.UpdateJobRequest
	if err := decodeRequiredReadBody(c, &req); err != nil {
		if errors.Is(err, automationpkg.ErrInvalidRequiredRead) {
			h.respondError(c, http.StatusUnprocessableEntity, automationpkg.ErrInvalidRequiredRead)
			return
		}
		if _, ok := errors.AsType[*time.ParseError](err); ok {
			h.respondError(c, http.StatusUnprocessableEntity, automationpkg.ErrInvalidExpiresAt)
			return
		}
		h.respondError(
			c,
			http.StatusBadRequest,
			NewAutomationValidationError(
				fmt.Errorf("%s: decode automation job update request: %w", h.transportName(), err),
			),
		)
		return
	}
	if !allowAutomationPrecheck(c, req.Precheck) {
		return
	}
	if !req.HasChanges() {
		h.respondError(
			c,
			http.StatusBadRequest,
			NewAutomationValidationError(errors.New("automation job update must include at least one field")),
		)
		return
	}

	current, err := manager.GetJob(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}
	if !mutationScope.Matches(current.ProfileID) {
		h.respondError(c, http.StatusNotFound, automationpkg.ErrJobNotFound)
		return
	}

	updated, err := updateAutomationJob(c.Request.Context(), manager, current, req)
	if err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}

	schedulerStateByID := h.automationSchedulerStateByJobIDBestEffort(c.Request.Context(), manager, "update_job")

	payload := JobPayloadFromJob(
		updated,
		schedulerNextRunFromMap(schedulerStateByID, updated.ID),
		schedulerStatePointerFromMap(schedulerStateByID, updated.ID),
	)
	if err := h.decorateAutomationJobOwner(c.Request.Context(), &payload); err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}
	c.JSON(http.StatusOK, contract.JobResponse{Job: payload})
}

// DeleteAutomationJob removes one dynamic automation job definition.
func (h *BaseHandlers) DeleteAutomationJob(c *gin.Context) {
	manager, ok := h.requireAutomationManager(c)
	if !ok {
		return
	}
	mutationScope, err := h.resolveProfileMutationScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}

	current, err := manager.GetJob(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}
	if !mutationScope.Matches(current.ProfileID) {
		h.respondError(c, http.StatusNotFound, automationpkg.ErrJobNotFound)
		return
	}
	if current.Source != automationpkg.JobSourceDynamic {
		h.respondError(
			c,
			http.StatusBadRequest,
			NewAutomationValidationError(errors.New("managed automation jobs cannot be deleted")),
		)
		return
	}

	if err := manager.DeleteJob(c.Request.Context(), current.ID); err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}
	c.Status(http.StatusNoContent)
}

// TriggerAutomationJob forces one immediate manual automation run.
func (h *BaseHandlers) TriggerAutomationJob(c *gin.Context) {
	manager, ok := h.requireAutomationManager(c)
	if !ok {
		return
	}
	mutationScope, err := h.resolveProfileMutationScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	job, err := manager.GetJob(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}
	if !mutationScope.Matches(job.ProfileID) {
		h.respondError(c, http.StatusNotFound, automationpkg.ErrJobNotFound)
		return
	}

	wait, err := strconv.ParseBool(c.DefaultQuery("wait", "false"))
	if err != nil {
		h.respondError(c, http.StatusBadRequest, NewAutomationValidationError(errors.New("wait must be a boolean")))
		return
	}
	waitTimeout, err := automationpkg.ParseJobWaitTimeout(wait, c.Query("timeout"))
	if err != nil {
		h.respondError(c, http.StatusBadRequest, NewAutomationValidationError(err))
		return
	}
	run, err := manager.StartJob(c.Request.Context(), job.ID, waitTimeout)
	if err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}
	run.ProfileID = job.ProfileID
	payload := RunPayloadFromRun(run)
	if err := h.decorateAutomationRunOwner(c.Request.Context(), &payload); err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}
	c.JSON(http.StatusOK, contract.RunResponse{Run: payload})
}

// AutomationJobRuns returns run history for one automation job.
func (h *BaseHandlers) AutomationJobRuns(c *gin.Context) {
	manager, ok := h.requireAutomationManager(c)
	if !ok {
		return
	}

	readScope, err := h.resolveProfileReadScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	job, err := manager.GetJob(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.respondError(c, StatusForAutomationError(err), err)
		return
	}
	if !readScope.Matches(job.ProfileID) {
		h.respondError(c, http.StatusNotFound, automationpkg.ErrJobNotFound)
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
	query.JobID = job.ID
	query.TriggerID = ""
	query.ReadScope = readScope

	h.respondAutomationRuns(c, query)
}
