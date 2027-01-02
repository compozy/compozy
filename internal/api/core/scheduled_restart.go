package core

import (
	"context"
	"errors"
	"net/http"

	"github.com/compozy/compozy/internal/admission"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/update"
	"github.com/gin-gonic/gin"
)

var (
	ErrScheduleChanged         = errors.New("scheduled restart changed")
	ErrRestartAlreadyScheduled = errors.New("restart already scheduled")
	ErrNoScheduledRestart      = errors.New("no scheduled restart")
)

type RestartScheduler interface {
	ScheduleRestart(context.Context, contract.ScheduleRestartRequest, tools.Scope) (*contract.ScheduledRestart, error)
	ScheduledRestart(context.Context, string, tools.Scope) (*contract.ScheduledRestart, error)
	AnswerScheduledRestart(
		context.Context,
		string,
		contract.ScheduledRestartAnswer,
		tools.Scope,
	) (*contract.ScheduledRestart, error)
}

func RegisterScheduledRestartRoutes(api gin.IRouter, h *BaseHandlers) {
	group := api.Group("/daemon")
	group.GET("/restart-impact", h.GetRestartImpact)
	group.GET("/restarts", h.handleRestartReport)
	group.GET("/restarts/:id", h.handleRestartReport)
	group.POST("/restarts/:id/continue", h.handleRestartReport)
	group.POST("/scheduled-restarts", h.handleSchedule)
	group.GET("/scheduled-restarts", h.handleSchedule)
	group.GET("/scheduled-restarts/:id", h.handleSchedule)
	group.POST("/scheduled-restarts/:id/answer", h.handleSchedule)
}

func (h *BaseHandlers) restartScope(c *gin.Context) (tools.Scope, bool) {
	if !projectOperator(c) {
		c.JSON(
			http.StatusForbidden,
			contract.ErrorPayload{Code: personOnlyErrorCode, Error: "Only the operator can manage daemon restarts."},
		)
		return tools.Scope{}, false
	}
	scope, err := h.resolveProfileReadScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return tools.Scope{}, false
	}
	return tools.Scope{
		Operator:    true,
		ProfileID:   scope.ProfileID,
		AllProfiles: scope.AllProfiles,
		WorkspaceID: c.Query("workspace_id"),
	}, true
}

func (h *BaseHandlers) GetRestartImpact(c *gin.Context) {
	scope, ok := h.restartScope(c)
	if !ok {
		return
	}
	service, ok := h.DrainController.(interface {
		RestartImpact(context.Context, tools.Scope) (contract.RestartImpact, error)
	})
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, errDrainControllerUnavailable)
		return
	}
	impact, err := service.RestartImpact(c.Request.Context(), scope)
	if err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, impact)
}

func (h *BaseHandlers) handleSchedule(c *gin.Context) {
	scope, ok := h.restartScope(c)
	if !ok {
		return
	}
	service, ok := h.DrainController.(RestartScheduler)
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, errDrainControllerUnavailable)
		return
	}
	id := c.Param("id")
	ctx := c.Request.Context()
	status := http.StatusOK
	var record *contract.ScheduledRestart
	var err error
	switch {
	case c.Request.Method == http.MethodGet:
		record, err = service.ScheduledRestart(ctx, id, scope)
	case id != "":
		var answer contract.ScheduledRestartAnswer
		if err = c.ShouldBindJSON(
			&answer,
		); err != nil || answer.Revision < 1 ||
			(answer.Answer != "restart_now" && answer.Answer != "keep_waiting" && answer.Answer != "cancel") {
			h.respondError(c, http.StatusBadRequest, errors.New("invalid scheduled restart answer"))
			return
		}
		record, err = service.AnswerScheduledRestart(ctx, id, answer, scope)
	default:
		var req contract.ScheduleRestartRequest
		if err = c.ShouldBindJSON(&req); err != nil {
			h.respondError(c, http.StatusBadRequest, err)
			return
		}
		if req.Action == "update" {
			if _, err = settingsUpdateTargets(req.Targets); err != nil {
				h.respondError(c, http.StatusBadRequest, err)
				return
			}
		} else if req.Action != "restart" || len(req.Targets) != 0 {
			h.respondError(c, http.StatusBadRequest, errors.New("invalid scheduled restart action"))
			return
		}
		status = http.StatusAccepted
		record, err = service.ScheduleRestart(ctx, req, scope)
	}
	if err != nil {
		h.respondScheduleError(c, err)
		return
	}
	c.JSON(status, contract.ScheduledRestartResponse{ScheduledRestart: record})
}

func (h *BaseHandlers) respondScheduleError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, admission.ErrCommitted), errors.Is(err, ErrScheduleChanged):
		c.JSON(
			http.StatusConflict,
			contract.ErrorPayload{
				Code:  "schedule_changed",
				Error: "This scheduled restart changed. Read it, then try again.",
			},
		)
	case errors.Is(err, ErrRestartAlreadyScheduled):
		c.JSON(
			http.StatusConflict,
			contract.ErrorPayload{
				Code:  "restart_already_scheduled",
				Error: "A restart already waits. Cancel it or choose Restart now.",
			},
		)
	case errors.Is(err, ErrNoScheduledRestart):
		c.JSON(
			http.StatusNotFound,
			contract.ErrorPayload{Code: "no_scheduled_restart", Error: "No restart is scheduled."},
		)
	default:
		h.respondError(c, http.StatusInternalServerError, err)
	}
}

// ScheduledSwap is registered only on the daemon's local Unix socket.
func (h *BaseHandlers) ScheduledSwap(c *gin.Context) {
	if _, remote := remotehost.PrincipalFromContext(c.Request.Context()); remote || !projectOperator(c) {
		c.AbortWithStatus(http.StatusForbidden)
		return
	}
	service, ok := h.DrainController.(interface {
		ScheduledSwap(context.Context, update.SwapRequest) (update.SwapReply, error)
	})
	if !ok {
		c.AbortWithStatus(http.StatusServiceUnavailable)
		return
	}
	var req update.SwapRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}
	reply, err := service.ScheduledSwap(c.Request.Context(), req)
	if err != nil {
		h.respondError(c, http.StatusConflict, err)
		return
	}
	c.JSON(http.StatusOK, reply)
}
