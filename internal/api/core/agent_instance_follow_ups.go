package core

import (
	"context"
	"errors"
	"net/http"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/followups"
	"github.com/gin-gonic/gin"
)

func (h *BaseHandlers) updateInstanceAutomation(c *gin.Context, request agentInstanceUpdateBody) {
	ctx := c.Request.Context()
	if !projectOperator(c) {
		c.JSON(
			http.StatusForbidden,
			contract.ErrorPayload{Code: personOnlyErrorCode, Error: "Only the operator can change this setting."},
		)
		return
	}
	instance, ok := h.instanceTarget(c, "automation_update")
	if !ok {
		return
	}
	repo, ok := h.AgentInstances.Store.(interface {
		SetInstanceAutomation(context.Context, string, *bool, *bool) (agentinstance.Instance, error)
	})
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, responseMessageError("Instance settings are unavailable."))
		return
	}
	updated, err := repo.SetInstanceAutomation(ctx, instance.ID, request.FollowUpsEnabled, request.AutoMemoryEnabled)
	if err != nil {
		h.instanceError(c, err)
		return
	}
	if h.AgentInstances.AfterDisposition != nil {
		h.AgentInstances.AfterDisposition(updated)
	}
	payload, err := h.AgentInstances.Payload(ctx, updated)
	if err != nil {
		h.instanceError(c, err)
		return
	}
	c.JSON(http.StatusOK, contract.AgentInstanceResponse{Instance: payload})
}

func (h *BaseHandlers) AgentInstanceFollowUps(c *gin.Context) {
	ctx := c.Request.Context()
	if h.AgentInstances == nil || h.AgentInstances.FollowUps == nil {
		h.respondError(c, http.StatusServiceUnavailable, responseMessageError("Follow-ups are unavailable."))
		return
	}
	service := h.AgentInstances.FollowUps
	id := c.Param("id")
	verb := "follow_up_write"
	if c.Request.Method == http.MethodGet {
		verb = "reports"
	}
	if id == "@owner" && c.Request.Method == http.MethodPatch {
		// Resolve the CLI shorthand only after authentication. Authorize the resulting target as usual.
		if _, ok := h.instanceActor(c); !ok {
			return
		}
		item, err := service.GetByID(ctx, c.Param("follow_up_id"))
		if err != nil {
			h.followUpError(c, err)
			return
		}
		id = item.InstanceID
	}
	instance, ok := h.instanceByID(c, id, verb)
	if !ok {
		return
	}
	if instance.ArchivedAt != nil && c.Request.Method != http.MethodGet {
		h.instanceError(c, agentinstance.ErrNotFound)
		return
	}
	switch c.Request.Method {
	case http.MethodGet:
		rows, err := service.List(ctx, followups.Filter{InstanceID: id, State: c.Query("state")})
		if err != nil {
			h.followUpError(c, err)
			return
		}
		if rows == nil {
			rows = []followups.Item{}
		}
		c.JSON(http.StatusOK, contract.FollowUpsResponse{FollowUps: rows})
	case http.MethodPost:
		var input contract.AddFollowUpRequest
		if err := decodeAuthoredJSONBody(c, &input, false); err != nil {
			h.respondError(c, http.StatusBadRequest, err)
			return
		}
		item, err := service.Add(ctx, input.Input(id))
		if err != nil {
			h.followUpError(c, err)
			return
		}
		c.JSON(http.StatusCreated, contract.FollowUpResponse{FollowUp: item})
	case http.MethodPatch:
		var input contract.UpdateFollowUpRequest
		if err := decodeAuthoredJSONBody(c, &input, false); err != nil {
			h.respondError(c, http.StatusBadRequest, err)
			return
		}
		agent := !projectOperator(c)
		item, err := service.Update(ctx, input.Input(id, c.Param("follow_up_id"), agent))
		if err != nil {
			h.followUpError(c, err)
			return
		}
		c.JSON(http.StatusOK, contract.FollowUpResponse{FollowUp: item})
	}
}

func (h *BaseHandlers) followUpError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, followups.ErrInvalid):
		h.respondError(c, http.StatusBadRequest, err)
	case errors.Is(err, followups.ErrConflict):
		h.respondError(c, http.StatusConflict, err)
	case errors.Is(err, followups.ErrNotFound):
		h.respondError(c, http.StatusNotFound, err)
	case errors.Is(err, followups.ErrNeedsPerson):
		c.JSON(http.StatusForbidden, contract.ErrorPayload{
			Code: "follow_up_needs_person", Error: followups.NeedsPersonMessage,
		})
	case errors.Is(err, followups.ErrEvidenceRequired):
		c.JSON(http.StatusBadRequest, contract.ErrorPayload{
			Code: "follow_up_evidence_required", Error: followups.EvidenceRequiredMessage,
		})
	case errors.Is(err, followups.ErrForbidden):
		c.JSON(
			http.StatusForbidden,
			contract.ErrorPayload{Code: personOnlyErrorCode, Error: "Only the operator can dismiss a follow-up."},
		)
	default:
		h.instanceError(c, err)
	}
}
