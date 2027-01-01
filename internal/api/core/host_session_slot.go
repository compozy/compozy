package core

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
)

func validHostPlacement(c *gin.Context, req *contract.CreateSessionRequest) bool {
	if req.ReservationID == "" && req.Placed == nil {
		return true
	}
	_, allowed := hostOperator(c, remoteproto.ScopeSessions, false)
	if allowed && req.Computer == "" && req.ProjectComputerID == "" {
		if req.Placed == nil {
			return true
		}
		switch req.Placed.Reason {
		case "all_full", "named":
			if req.ReservationID == "" {
				return true
			}
		case "local_available", "preferred_computer", "local_full", "local_pressure",
			"local_execution_disabled", "no_other_computer", "local_on_battery", "local_low_disk", "shared_checkout",
			"local_checkout_state", "local_resource", "not_permitted":
			if req.ReservationID != "" {
				return true
			}
		}
	}
	c.AbortWithStatusJSON(
		http.StatusBadRequest,
		contract.ErrorPayload{Code: invalidRequestCode, Error: "Check the placement reason and reservation ID."},
	)
	return false
}

// The replay check precedes consumption. A repeated create can return a session after its grant ends.
func (h *BaseHandlers) beginHostSession(c *gin.Context, req *contract.CreateSessionRequest) (func(), bool) {
	if req.ReservationID == "" && (req.Placed == nil || req.Placed.Reason != "all_full") {
		return func() {}, true
	}
	owner, ok := requireHostOperator(c, remoteproto.ScopeSessions, false)
	if !ok {
		return nil, false
	}
	ledger, ok := h.slotLedger(c)
	if !ok {
		return nil, false
	}
	ctx, release, err := ledger.BeginSlot(c.Request.Context(), owner, req.ReservationID, h.HostLimits().Effective)
	if errors.Is(err, session.ErrSlotReservation) {
		invalidHostReservation(c)
		return nil, false
	}
	if errors.Is(err, session.ErrAutomaticLimit) {
		c.AbortWithStatusJSON(
			http.StatusConflict,
			contract.ErrorPayload{Code: "automatic_limit_reached", Error: "This computer has no free automatic slot."},
		)
		return nil, false
	}
	if err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return nil, false
	}
	c.Request = c.Request.WithContext(ctx)
	return release, true
}
