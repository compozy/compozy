package core

import (
	"net/http"
	"strconv"

	"github.com/compozy/compozy/internal/cases"
	"github.com/gin-gonic/gin"
)

func (h *BaseHandlers) casePageLimit(c *gin.Context) (int, bool) {
	if c.Query("limit") == "" {
		return 0, true
	}
	limit, err := strconv.Atoi(c.Query("limit"))
	if err != nil || limit < 1 || limit > 100 {
		h.caseError(c, &cases.FilterError{Field: limitKey})
		return 0, false
	}
	return limit, true
}

func (h *BaseHandlers) GetCaseAttempts(c *gin.Context) {
	access, ok := h.caseAccess(c)
	if !ok {
		return
	}
	limit, ok := h.casePageLimit(c)
	if !ok {
		return
	}
	page, err := h.caseService().Attempts(c.Request.Context(), c.Param("id"), cases.AttemptsQuery{
		StepID: c.Query("step_id"), AttemptID: c.Query(attemptIDQueryKey), Cursor: c.Query("cursor"), Limit: limit,
	}, access)
	if err != nil {
		h.caseError(c, err)
		return
	}
	c.JSON(http.StatusOK, page)
}

func (h *BaseHandlers) GetCaseEvents(c *gin.Context) {
	access, ok := h.caseAccess(c)
	if !ok {
		return
	}
	limit, ok := h.casePageLimit(c)
	if !ok {
		return
	}
	page, err := h.caseService().Events(c.Request.Context(), c.Param("id"), cases.EventsQuery{
		Kinds: c.QueryArray("kind"), From: c.Query("from"), Cursor: c.Query("cursor"), Limit: limit,
	}, access)
	if err != nil {
		h.caseError(c, err)
		return
	}
	c.JSON(http.StatusOK, page)
}
