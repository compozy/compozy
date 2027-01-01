package core

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/compozy/compozy/internal/admission"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/uilocale"
	"github.com/compozy/compozy/internal/worktree"
)

func (h *BaseHandlers) admitLocalSessionCreation(c *gin.Context) bool {
	if h.Computers != nil && !h.Computers.LocalSettings().LocalRunAgents {
		h.respondError(c, http.StatusConflict, admission.ErrLocalExecutionDisabled)
		return false
	}
	return true
}

func (h *BaseHandlers) validateAutoSessionCaller(c *gin.Context, req *contract.CreateSessionRequest) bool {
	ctx := c.Request.Context()
	if p, remote := remotehost.PrincipalFromContext(ctx); remote {
		RespondRemoteError(c, remotehost.OperatorRouteRejection("/c/auto/api/sessions", p.Browser))
		return false
	}
	if !projectOperator(c) {
		c.AbortWithStatusJSON(http.StatusForbidden, contract.ErrorPayload{
			Code: "computer_placement_denied", Error: "Computer placement requires a local operator.",
		})
		return false
	}
	if computers.CarriesClaimToken(c.Request) {
		h.computerResult(c, 0, nil, computers.ErrClaimToken)
		return false
	}
	if (req.PlacementRuntime != nil && strings.TrimSpace(req.PlacementRuntime.Provider) == "") ||
		strings.TrimSpace(req.Workspace) == "" ||
		req.WorkspacePath != "" {
		invalidComputerBody(c)
		return false
	}
	return h.computersReady(c)
}

func (h *BaseHandlers) createAutoSession(c *gin.Context, req contract.CreateSessionRequest) {
	if !h.validateAutoSessionCaller(c, &req) {
		return
	}
	profile, err := h.resolveProfileMutationSelection(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	ctx := c.Request.Context()
	key := sessionCreateKey{profileID: profile.Scope.ProfileID, id: strings.TrimSpace(req.IdempotencyKey)}
	binding, finish, err := h.placements.claim(ctx, key, req, h.nowUTC)
	if errors.Is(err, errSessionCreateKeyReused) {
		c.AbortWithStatusJSON(
			http.StatusConflict,
			contract.ErrorPayload{
				Code:  deriveCodeIdempotencyConflict,
				Error: "This idempotency key was already used for a different create request.",
			},
		)
		return
	}
	if err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return
	}
	defer finish()
	service := h.PlacementService()
	d := binding.decision
	grant := computers.Reservation{ID: binding.reservationID}
	r := binding.input
	replay := d.Chosen.ComputerID != ""
	for {
		if d.Chosen.ComputerID == "" {
			r, err = h.SessionPlacementRequest(ctx, &req, profile.ProfileName)
			if err != nil {
				h.computerResult(c, 0, nil, err)
				return
			}
			binding.input = r
			d, grant, err = service.Reserve(ctx, r)
			if err != nil {
				h.computerResult(c, 0, nil, err)
				return
			}
		}
		binding.decision, binding.reservationID = d, grant.ID
		result := h.tryPlacedSession(c, &req, profile.ProfileName, d, grant, replay)
		if result.outcome == placementAccepted || result.outcome == placementUnconfirmed {
			return
		}
		binding.decision = computers.PlacementDecision{}
		binding.reservationID = ""
		if replay && result.outcome == placementStale {
			// The target checked the key before the grant. Nothing started, so take a fresh sample once.
			replay = false
			d = computers.PlacementDecision{}
			continue
		}
		if result.refusal == "" {
			return
		}
		replay = false
		if d.Chosen.State != computers.Available && result.refusal == computers.AutomaticLimitReached {
			h.computerResult(c, 0, nil, computers.NoEligibleComputer(
				map[string]string{string(d.Chosen.ComputerID): string(result.refusal)},
			))
			return
		}
		d, grant, err = service.Retry(ctx, r, d, result.refusal)
		if err != nil {
			h.computerResult(c, 0, nil, err)
			return
		}
	}
}

type placementOutcome uint8

const (
	placementUnbound placementOutcome = iota
	placementAccepted
	placementUnconfirmed
	placementStale
)

type placementAttempt struct {
	outcome placementOutcome
	refusal computers.CandidateState
}

func (h *BaseHandlers) tryPlacedSession(
	c *gin.Context,
	original *contract.CreateSessionRequest,
	profile string,
	d computers.PlacementDecision,
	grant computers.Reservation,
	replay bool,
) placementAttempt {
	req := *original
	req.ProjectComputerID, req.Workspace, req.WorkspacePath = "", d.Chosen.WorkspaceID, ""
	req.ReservationID, req.Placed, req.PlacementRuntime = grant.ID, placementInput(d), nil
	if d.Chosen.ComputerID != computers.LocalID {
		req.Computer = ""
		result := h.createPlacedRemoteSession(c, d.Chosen, profile, &req, replay)
		if result.outcome != placementAccepted && grant.Release != nil {
			grant.Release()
		}
		return result
	}
	if grant.Release != nil {
		defer grant.Release()
	}
	return h.createLocalSession(c, req, computers.LocalID, replay)
}

func (h *BaseHandlers) createPlacedRemoteSession(
	c *gin.Context,
	target computers.PlacementCandidate,
	profile string,
	req *contract.CreateSessionRequest,
	replay bool,
) placementAttempt {
	body, err := json.Marshal(req)
	if err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return placementAttempt{}
	}
	wait := 30 * time.Second
	if req.NewWorktree != nil {
		wait = worktree.MoveProjectTimeout
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), wait)
	defer cancel()
	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		"/api/sessions?profile="+url.QueryEscape(profile),
		bytes.NewReader(body),
	)
	if err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return placementAttempt{}
	}
	request.Header.Set("Content-Type", gin.MIMEJSON)
	request.Header.Set("Accept-Language", uilocale.FromRequest(c.Request).Tag())
	response, err := h.Computers.RoundTrip(ctx, target.ComputerID, request)
	if err != nil {
		return unconfirmedSession(c, target.Name, req.IdempotencyKey)
	}
	defer closePlacementBody(response.Body)
	reader := http.MaxBytesReader(nil, response.Body, maxComputerResponseBytes)
	if response.StatusCode != http.StatusCreated {
		var failure contract.ErrorPayload
		if err := json.UnmarshalRead(
			reader,
			&failure,
		); err != nil ||
			response.StatusCode >= http.StatusInternalServerError {
			return unconfirmedSession(c, target.Name, req.IdempotencyKey)
		}
		if replay && response.StatusCode == http.StatusForbidden && failure.Code == "invalid_reservation" {
			return placementAttempt{outcome: placementStale}
		}
		if response.StatusCode == http.StatusConflict {
			switch failure.Code {
			case "automatic_limit_reached",
				hostExecutionOff,
				hostAgentMissing,
				hostModelMissing,
				hostProviderMissing,
				hostProjectMissing,
				hostNotPermitted,
				hostSkillMissing,
				hostMCPMissing,
				"on_battery",
				"low_disk",
				hostCPUBusy,
				hostMemoryBusy:
				return placementAttempt{refusal: computers.CandidateState(failure.Code)}
			}
		}
		c.JSON(response.StatusCode, failure)
		return placementAttempt{}
	}
	var result contract.SessionResponse
	if err := json.UnmarshalRead(reader, &result); err != nil || result.Session.ID == "" {
		return unconfirmedSession(c, target.Name, req.IdempotencyKey)
	}
	result.ComputerID = target.ComputerID
	c.JSON(http.StatusCreated, result)
	return placementAttempt{outcome: placementAccepted}
}

func unconfirmedSession(c *gin.Context, name, key string) placementAttempt {
	message := "native_placement_unconfirmed"
	if strings.TrimSpace(key) == "" {
		message += "_without_key"
	}
	c.AbortWithStatusJSON(
		http.StatusServiceUnavailable,
		contract.ErrorPayload{
			Code:  "session_create_unconfirmed",
			Error: uilocale.FromRequest(c.Request).Format(message, map[string]string{"computer": name}),
		},
	)
	return placementAttempt{outcome: placementUnconfirmed}
}
