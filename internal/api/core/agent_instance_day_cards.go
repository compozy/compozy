package core

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/gin-gonic/gin"
)

type dayCardReader interface {
	CurrentDay(context.Context, string) (string, error)
	ListDayCards(context.Context, string, int) ([]agentinstance.DayCard, error)
}

func (api *AgentInstanceAPI) DayCards(
	ctx context.Context,
	id string,
	limit int,
) (contract.AgentInstanceDayCardsResponse, error) {
	var result contract.AgentInstanceDayCardsResponse
	reader, ok := api.Store.(dayCardReader)
	if !ok {
		return result, errors.New("day cards are unavailable")
	}
	if limit == 0 {
		limit = agentinstance.DefaultDayCardLimit
	}
	cards, err := reader.ListDayCards(ctx, id, limit)
	if err != nil {
		return result, err
	}
	result.Today, err = reader.CurrentDay(ctx, id)
	if err != nil {
		return result, err
	}
	result.DayCards = cards
	return result, nil
}

func (h *BaseHandlers) ListAgentInstanceDayCards(c *gin.Context) {
	instance, ok := h.instanceTarget(c, "reports")
	if !ok {
		return
	}
	limit := agentinstance.DefaultDayCardLimit
	if values, exists := c.GetQueryArray("limit"); exists {
		var err error
		limit, err = strconv.Atoi(values[0])
		if err != nil || len(values) != 1 || limit < 1 || limit > agentinstance.MaxDayCardLimit {
			h.respondError(c, http.StatusUnprocessableEntity, errors.New("the day card limit must be from 1 to 90"))
			return
		}
	}
	cards, err := h.AgentInstances.DayCards(c.Request.Context(), instance.ID, limit)
	if err != nil {
		h.instanceError(c, err)
		return
	}
	c.JSON(http.StatusOK, cards)
}
