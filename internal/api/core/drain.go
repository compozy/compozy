package core

import (
	"errors"
	"net/http"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/gin-gonic/gin"
)

var errDrainControllerUnavailable = errors.New("api: daemon drain controller is unavailable")

// GetDrainStatus reports admission and in-flight work without changing either.
func (h *BaseHandlers) GetDrainStatus(c *gin.Context) {
	if h == nil || h.DrainController == nil {
		RespondError(c, http.StatusServiceUnavailable, errDrainControllerUnavailable, false)
		return
	}
	status, err := h.DrainController.DrainStatus(c.Request.Context())
	if err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, status)
}

// DrainDaemon closes new-work admission without interrupting admitted work.
func (h *BaseHandlers) DrainDaemon(c *gin.Context) {
	h.setDaemonDrainState(c, true)
}

// UndrainDaemon restores new-work admission.
func (h *BaseHandlers) UndrainDaemon(c *gin.Context) {
	h.setDaemonDrainState(c, false)
}

func (h *BaseHandlers) setDaemonDrainState(c *gin.Context, draining bool) {
	if h == nil || h.DrainController == nil {
		RespondError(c, http.StatusServiceUnavailable, errDrainControllerUnavailable, false)
		return
	}
	owner := ""
	if h.transportName() == transportNameUDSAPI {
		owner = c.GetHeader(contract.DrainOwnerHeader)
	}
	var err error
	if draining {
		err = h.DrainController.DrainFor(c.Request.Context(), owner)
	} else {
		err = h.DrainController.UndrainFor(c.Request.Context(), owner)
	}
	if err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}
	h.GetDrainStatus(c)
}
