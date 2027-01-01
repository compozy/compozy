package core

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
)

func validPlacementCause(input *contract.SessionPlacementInput) bool {
	if input == nil || input.Cause == "" {
		return true
	}
	return input.Reason == placementLocalPressure && (input.Cause == hostCPUBusy || input.Cause == hostMemoryBusy)
}

func validHostPlacement(c *gin.Context, req *contract.CreateSessionRequest) bool {
	if req.ReservationID == "" && req.Placed == nil {
		return true
	}
	_, allowed := hostOperator(c, remoteproto.ScopeSessions, false)
	if allowed && validPlacementCause(req.Placed) && req.Computer == "" && req.ProjectComputerID == "" {
		if req.Placed == nil {
			return true
		}
		switch req.Placed.Reason {
		case "all_full", placementNamed:
			if req.ReservationID == "" {
				return true
			}
		case "local_available", "preferred_computer", "local_full", placementLocalPressure,
			hostExecutionOff, string(computers.LocalUnavailable), "local_on_battery", "local_low_disk", "shared_checkout",
			"local_resource", hostNotPermitted:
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
func (h *BaseHandlers) beginHostSession(
	c *gin.Context,
	req *contract.CreateSessionRequest,
) (func(), bool, computers.CandidateState) {
	// Both all_full and a local no_other_computer use normal admission without a grant.
	if req.ReservationID == "" && (req.Placed == nil || req.Placed.Reason == placementNamed) {
		return func() {}, true, ""
	}
	owner := string(computers.LocalID)
	if req.Computer != computers.AutoPlacement {
		var ok bool
		owner, ok = requireHostOperator(c, remoteproto.ScopeSessions, false)
		if !ok {
			return nil, false, ""
		}
	}
	ledger, ok := h.slotLedger(c)
	if !ok {
		return nil, false, ""
	}
	ctx, release, err := ledger.BeginSlot(c.Request.Context(), owner, req.ReservationID, h.HostLimits().Effective)
	if errors.Is(err, session.ErrSlotReservation) {
		invalidHostReservation(c)
		return nil, false, ""
	}
	if errors.Is(err, session.ErrAutomaticLimit) {
		if owner == string(computers.LocalID) {
			return nil, false, computers.AutomaticLimitReached
		}
		c.AbortWithStatusJSON(
			http.StatusConflict,
			contract.ErrorPayload{Code: "automatic_limit_reached", Error: "This computer has no free automatic slot."},
		)
		return nil, false, ""
	}
	if err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return nil, false, ""
	}
	c.Request = c.Request.WithContext(ctx)
	return release, true, ""
}
