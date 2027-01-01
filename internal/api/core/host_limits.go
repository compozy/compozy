package core

import (
	"context"
	"errors"
	"net/http"
	"runtime"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
)

type hostSlotLedger interface {
	AgentHardLimit() int
	OccupiedSlots() int
	ReserveSlot(session.SlotRequest, int) (session.SlotGrant, error)
	ReleaseSlot(string, string) error
	BeginSlot(context.Context, string, string, int) (context.Context, func(), error)
}

var _ hostSlotLedger = (*session.Manager)(nil)

func hostLimits(cpus int, memory uint64, configured, hard int) contract.HostLimitsResponse {
	calculated := cpus / 2
	if memory > 0 {
		calculated = min(calculated, (int(memory>>30)-4)/2)
	}
	calculated = max(1, min(12, calculated))
	result := contract.HostLimitsResponse{
		Configured:          configured,
		Calculated:          calculated,
		MaxConcurrentAgents: hard,
		Effective:           calculated,
		LimitSource:         "calculated",
	}
	if configured > 0 {
		result.Effective, result.LimitSource = configured, "configured"
	}
	if hard > 0 && hard < result.Effective {
		result.Effective, result.LimitSource = hard, "max_concurrent_agents"
	}
	return result
}

func (h *BaseHandlers) localHostSettings() config.ComputersConfig {
	if h.Computers != nil {
		return h.Computers.LocalSettings()
	}
	return h.Config.Computers
}

func (h *BaseHandlers) limitsForSample(sample *contract.HostResourcesResponse) contract.HostLimitsResponse {
	hard := h.Config.Limits.MaxConcurrentAgents
	if ledger, ok := h.Sessions.(hostSlotLedger); ok {
		hard = ledger.AgentHardLimit()
	}
	cpus := sample.CPUCount
	if cpus <= 0 {
		cpus = runtime.NumCPU()
	}
	var memory uint64
	if sample.MemTotal != nil {
		memory = *sample.MemTotal
	}
	return hostLimits(cpus, memory, h.localHostSettings().AutomaticLimit, hard)
}

func (h *BaseHandlers) HostLimits() contract.HostLimitsResponse {
	sample := h.hostLoadSample()
	return h.limitsForSample(&sample)
}

func hostOperator(c *gin.Context, scope remoteproto.Scope, local bool) (string, bool) {
	ctx := c.Request.Context()
	p, linked := remotehost.PrincipalFromContext(ctx)
	if !projectOperator(c) || computers.CarriesClaimToken(c.Request) {
		return "", false
	}
	if !linked {
		return "", local
	}
	if p.Browser || (p.Kind != remoteproto.DeviceKindDesktop && p.Kind != remoteproto.DeviceKindCLI) ||
		p.DeviceID == "" ||
		!p.Scopes[scope] {
		return "", false
	}
	return "device:" + string(p.DeviceID), true
}

func requireHostOperator(c *gin.Context, scope remoteproto.Scope, local bool) (string, bool) {
	c.Header(cacheControlHeader, cacheControlNoStore)
	owner, ok := hostOperator(c, scope, local)
	if !ok {
		c.AbortWithStatusJSON(
			http.StatusForbidden,
			contract.ErrorPayload{Code: "computer_placement_denied", Error: "This caller cannot use host placement."},
		)
	}
	return owner, ok
}

func (h *BaseHandlers) GetHostLimits(c *gin.Context) {
	if _, ok := requireHostOperator(c, remoteproto.ScopeSessions, true); ok {
		c.JSON(http.StatusOK, h.HostLimits())
	}
}

func (h *BaseHandlers) PatchHostLimits(c *gin.Context) {
	if _, ok := requireHostOperator(c, remoteproto.ScopeSettings, true); !ok || !h.computersReady(c) {
		return
	}
	var input contract.PatchHostLimitsRequest
	if err := decodeStrictJSONBody(
		c,
		&input,
	); err != nil || input.AutomaticLimit == nil || *input.AutomaticLimit < 0 ||
		*input.AutomaticLimit > 100 {
		c.AbortWithStatusJSON(
			http.StatusBadRequest,
			contract.ErrorPayload{
				Code:  "invalid_request",
				Error: "computers.automatic_limit must be between 0 and 100.",
			},
		)
		return
	}
	_, err := h.Computers.PatchLocalSettings(
		c.Request.Context(),
		computers.LocalSettingsPatch{AutomaticLimit: input.AutomaticLimit},
	)
	h.computerResult(c, http.StatusOK, h.HostLimits(), err)
}

func (h *BaseHandlers) slotLedger(c *gin.Context) (hostSlotLedger, bool) {
	ledger, ok := h.Sessions.(hostSlotLedger)
	if !ok {
		c.AbortWithStatusJSON(
			http.StatusServiceUnavailable,
			contract.ErrorPayload{Code: "computers_unavailable", Error: "The slot ledger is unavailable."},
		)
	}
	return ledger, ok
}

func (h *BaseHandlers) ReserveHostSlot(c *gin.Context) {
	owner, ok := requireHostOperator(c, remoteproto.ScopeSessions, false)
	if !ok {
		return
	}
	var input contract.HostReservationRequest
	if err := decodeStrictJSONBody(
		c,
		&input,
	); err != nil || strings.TrimSpace(input.RequestID) == "" ||
		len(input.RequestID) > 256 {
		invalidComputerBody(c)
		return
	}
	ledger, ok := h.slotLedger(c)
	if !ok {
		return
	}
	if !h.localHostSettings().LocalRunAgents {
		c.JSON(http.StatusConflict, contract.HostReservationConflict{State: "local_execution_disabled"})
		return
	}
	grant, err := ledger.ReserveSlot(
		session.SlotRequest{Owner: owner, RequestID: input.RequestID},
		h.HostLimits().Effective,
	)
	if errors.Is(err, session.ErrAutomaticLimit) {
		c.JSON(http.StatusConflict, contract.HostReservationConflict{State: session.ErrAutomaticLimit.Error()})
		return
	}
	if err != nil {
		invalidComputerBody(c)
		return
	}
	c.JSON(http.StatusCreated, contract.HostReservationResponse{ReservationID: grant.ID, ExpiresAt: grant.ExpiresAt})
}

func (h *BaseHandlers) ReleaseHostSlot(c *gin.Context) {
	owner, ok := requireHostOperator(c, remoteproto.ScopeSessions, false)
	if !ok {
		return
	}
	ledger, ok := h.slotLedger(c)
	if !ok {
		return
	}
	if err := ledger.ReleaseSlot(owner, c.Param("id")); err != nil {
		invalidHostReservation(c)
		return
	}
	c.Status(http.StatusNoContent)
}

func invalidHostReservation(c *gin.Context) {
	c.AbortWithStatusJSON(
		http.StatusForbidden,
		contract.ErrorPayload{Code: "computer_placement_denied", Error: "This device cannot use this reservation."},
	)
}
