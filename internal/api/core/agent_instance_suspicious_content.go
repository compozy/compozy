package core

import (
	"encoding/json/v2"
	"errors"
	"net/http"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/contentscan"
	"github.com/gin-gonic/gin"
)

func (h *BaseHandlers) AgentInstanceSuspiciousContent(c *gin.Context) {
	operator := projectOperator(c)
	mutation := c.Request.Method == http.MethodPost
	if mutation && !operator {
		c.JSON(http.StatusForbidden, contract.ErrorPayload{
			Code: personOnlyErrorCode, Error: "Only the operator can release or dismiss a held item.",
		})
		return
	}
	instance, ok := h.instanceTarget(c, "reports")
	if !ok {
		return
	}
	repo, ok := h.AgentInstances.Store.(contentscan.Store)
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("held content is unavailable"))
		return
	}
	if mutation {
		h.resolveSuspiciousContent(c, repo, instance)
		return
	}
	items, err := repo.ListSuspiciousContent(c.Request.Context(), instance.ID)
	if err != nil {
		h.instanceError(c, err)
		return
	}
	response := contract.SuspiciousContentListResponse{Items: make([]contract.SuspiciousContentItem, len(items))}
	for i, item := range items {
		response.Items[i] = suspiciousContentPayload(item, operator)
	}
	c.JSON(http.StatusOK, response)
}

func (h *BaseHandlers) resolveSuspiciousContent(
	c *gin.Context, repo contentscan.Store, instance agentinstance.Instance,
) {
	var request contract.SuspiciousContentReleaseRequest
	err := json.UnmarshalRead(
		http.MaxBytesReader(c.Writer, c.Request.Body, 4096),
		&request,
		json.RejectUnknownMembers(true),
	)
	if err != nil || (request.Decision != "release" && request.Decision != dismissAction) {
		c.JSON(http.StatusUnprocessableEntity, contract.ErrorPayload{
			Code: "invalid_content_decision", Error: "Specify release or dismiss.",
		})
		return
	}
	item, err := repo.ResolveSuspiciousContent(
		c.Request.Context(), instance.ID, c.Param("item_id"), request.Decision == dismissAction,
	)
	switch {
	case errors.Is(err, contentscan.ErrNotFound):
		c.JSON(http.StatusNotFound, contract.ErrorPayload{
			Code: "suspicious_content_not_found", Error: "The held item does not exist.",
		})
	case errors.Is(err, contentscan.ErrConflict):
		c.JSON(http.StatusConflict, contract.ErrorPayload{
			Code: "suspicious_content_conflict", Error: "The item is no longer on hold.",
		})
	case err != nil:
		h.instanceError(c, err)
	default:
		if h.AgentInstances.AfterDisposition != nil {
			h.AgentInstances.AfterDisposition(instance)
		}
		c.JSON(http.StatusOK, contract.SuspiciousContentReleaseResponse{Item: suspiciousContentPayload(item, true)})
	}
}

func suspiciousContentPayload(item contentscan.Item, operator bool) contract.SuspiciousContentItem {
	result := contract.SuspiciousContentItem{
		ID: item.ID, InstanceID: item.InstanceID, SessionID: item.SessionID, TurnID: item.TurnID,
		Source: item.Source, Rule: item.Rule, State: item.State, CreatedAt: item.CreatedAt, ClearedAt: item.ClearedAt,
	}
	if operator {
		result.ContentRedacted = item.ContentRedacted
		result.SourceRef = item.SourceRef
		result.ContentDigest = item.ContentDigest
	}
	return result
}
