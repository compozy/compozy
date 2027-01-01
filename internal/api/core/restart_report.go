package core

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/tools"
	"github.com/gin-gonic/gin"
)

var (
	ErrRestartNotFound = errors.New("restart not found")
	ErrRestartPage     = errors.New("specify a valid report cursor and a limit from 1 to 50")
)

type RestartReports interface {
	RestartHistory(context.Context, tools.Scope, int) (contract.RestartHistory, error)
	RestartReport(context.Context, tools.Scope, string, int, string) (contract.RestartReport, error)
	ContinueRestart(context.Context, tools.Scope, string) (contract.RestartContinueResponse, error)
}

func (h *BaseHandlers) handleRestartReport(c *gin.Context) {
	service, ok := h.DrainController.(RestartReports)
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, errDrainControllerUnavailable)
		return
	}
	scope, ok := h.restartScope(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	id := c.Param("id")
	var result any
	var err error
	if c.Request.Method == http.MethodPost {
		if scope.AllProfiles {
			h.respondProfileReadScopeError(
				c,
				singleProfileReadError("Select one profile to continue interrupted turns."),
			)
			return
		}
		result, err = service.ContinueRestart(ctx, scope, id)
	} else {
		limit, parseErr := strconv.Atoi(c.DefaultQuery("limit", "20"))
		cursor := c.Query("cursor")
		if parseErr != nil || limit < 1 || limit > 50 || id == "" && cursor != "" {
			h.respondError(c, http.StatusBadRequest, ErrRestartPage)
			return
		}
		if id == "" {
			result, err = service.RestartHistory(ctx, scope, limit)
		} else {
			result, err = service.RestartReport(ctx, scope, id, limit, cursor)
		}
	}
	switch {
	case errors.Is(err, ErrRestartNotFound):
		h.respondError(c, http.StatusNotFound, err)
	case errors.Is(err, ErrRestartPage):
		h.respondError(c, http.StatusBadRequest, err)
	case err != nil:
		h.respondError(c, http.StatusInternalServerError, err)
	default:
		c.JSON(http.StatusOK, result)
	}
}
