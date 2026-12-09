package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/gin-gonic/gin"
)

const defaultSchedulerDrainTimeout = 30 * time.Second

// SchedulerService exposes daemon scheduler pause/resume/drain controls for Loop executions.
type SchedulerService interface {
	Status(ctx context.Context, actor actorpkg.Context) (contract.SchedulerStatusPayload, error)
	Pause(ctx context.Context, reason string, actor actorpkg.Context) (contract.SchedulerStatusPayload, error)
	Resume(ctx context.Context, reason string, actor actorpkg.Context) (contract.SchedulerStatusPayload, error)
	Drain(
		ctx context.Context,
		reason string,
		timeout time.Duration,
		actor actorpkg.Context,
	) (contract.SchedulerDrainResponse, error)
}

func (h *BaseHandlers) requireSchedulerService(c *gin.Context) (SchedulerService, bool) {
	if h.Scheduler == nil {
		h.respondError(
			c,
			http.StatusServiceUnavailable,
			fmt.Errorf("%s: scheduler service is not configured", h.transportName()),
		)
		return nil, false
	}
	return h.Scheduler, true
}

// GetScheduler exposes scheduler pause state and Loop execution queue pressure.
func (h *BaseHandlers) GetScheduler(c *gin.Context) {
	scheduler, ok := h.requireSchedulerService(c)
	if !ok {
		return
	}
	actor, err := h.actorContext(c, actionSchedulerStatus)
	if err != nil {
		h.respondError(c, StatusForActorError(err), err)
		return
	}
	status, err := scheduler.Status(c.Request.Context(), actor)
	if err != nil {
		h.respondError(c, StatusForActorError(err), err)
		return
	}
	c.JSON(http.StatusOK, contract.SchedulerStatusResponse{Scheduler: status})
}

// PauseScheduler pauses Loop execution dispatch globally.
func (h *BaseHandlers) PauseScheduler(c *gin.Context) {
	scheduler, ok := h.requireSchedulerService(c)
	if !ok {
		return
	}
	var req contract.SchedulerPauseRequest
	if err := decodeOptionalJSON(c, &req); err != nil {
		h.respondError(
			c,
			http.StatusBadRequest,
			NewActorValidationError(fmt.Errorf("%s: decode scheduler pause request: %w", h.transportName(), err)),
		)
		return
	}
	actor, err := h.actorContext(c, actionSchedulerPause)
	if err != nil {
		h.respondError(c, StatusForActorError(err), err)
		return
	}
	status, err := scheduler.Pause(c.Request.Context(), req.Reason, actor)
	if err != nil {
		h.respondError(c, StatusForActorError(err), err)
		return
	}
	c.JSON(http.StatusOK, contract.SchedulerStatusResponse{Scheduler: status})
}

// ResumeScheduler resumes Loop execution dispatch globally.
func (h *BaseHandlers) ResumeScheduler(c *gin.Context) {
	scheduler, ok := h.requireSchedulerService(c)
	if !ok {
		return
	}
	var req contract.SchedulerResumeRequest
	if err := decodeOptionalJSON(c, &req); err != nil {
		h.respondError(
			c,
			http.StatusBadRequest,
			NewActorValidationError(fmt.Errorf("%s: decode scheduler resume request: %w", h.transportName(), err)),
		)
		return
	}
	actor, err := h.actorContext(c, actionSchedulerResume)
	if err != nil {
		h.respondError(c, StatusForActorError(err), err)
		return
	}
	status, err := scheduler.Resume(c.Request.Context(), req.Reason, actor)
	if err != nil {
		h.respondError(c, StatusForActorError(err), err)
		return
	}
	c.JSON(http.StatusOK, contract.SchedulerStatusResponse{Scheduler: status})
}

// DrainScheduler pauses dispatch and waits up to timeout for active Loop execution leases to settle.
func (h *BaseHandlers) DrainScheduler(c *gin.Context) {
	scheduler, ok := h.requireSchedulerService(c)
	if !ok {
		return
	}
	var req contract.SchedulerDrainRequest
	if err := decodeOptionalJSON(c, &req); err != nil {
		h.respondError(
			c,
			http.StatusBadRequest,
			NewActorValidationError(fmt.Errorf("%s: decode scheduler drain request: %w", h.transportName(), err)),
		)
		return
	}
	timeout, err := schedulerDrainTimeout(req.TimeoutSeconds)
	if err != nil {
		h.respondError(c, http.StatusUnprocessableEntity, NewActorValidationError(err))
		return
	}
	actor, err := h.actorContext(c, actionSchedulerDrain)
	if err != nil {
		h.respondError(c, StatusForActorError(err), err)
		return
	}
	result, err := scheduler.Drain(c.Request.Context(), req.Reason, timeout, actor)
	if err != nil {
		h.respondError(c, StatusForActorError(err), err)
		return
	}
	c.JSON(http.StatusOK, result)
}

func schedulerDrainTimeout(seconds *int64) (time.Duration, error) {
	if seconds == nil {
		return defaultSchedulerDrainTimeout, nil
	}
	if *seconds < 0 {
		return 0, errors.New("scheduler timeout_seconds must be non-negative")
	}
	if *seconds > contract.SchedulerDrainTimeoutMaxSeconds {
		return 0, fmt.Errorf(
			"scheduler timeout_seconds must not exceed %d",
			contract.SchedulerDrainTimeoutMaxSeconds,
		)
	}
	return time.Duration(*seconds) * time.Second, nil
}
