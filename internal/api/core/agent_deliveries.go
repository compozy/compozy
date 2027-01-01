package core

import (
	"errors"
	"strconv"

	"github.com/compozy/compozy/internal/agentoutput"
	"github.com/compozy/compozy/internal/listcursor"
	"github.com/gin-gonic/gin"
)

func (h *BaseHandlers) ListAgentDeliveries(c *gin.Context) {
	if !h.requireOperatorOrGrantedAgent(c, "agent deliveries") {
		return
	}
	scope, err := h.resolveProfileReadScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	if scope.AllProfiles {
		h.respondProfileReadScopeError(c, singleProfileReadError("agent deliveries belong to one profile"))
		return
	}
	actor, ok := h.instanceActor(c)
	if !ok {
		return
	}
	selection := agentActivityScopes{handlers: h, context: c, profileID: scope.ProfileID, actor: actor}
	workspaces, err := selection.selectWorkspaces([]string{c.Query(workspaceQueryKey)})
	if err != nil {
		h.respondAgentActivityError(c, err)
		return
	}
	var reader agentoutput.Reader
	if h.AgentInstances != nil {
		if candidate, ok := h.AgentInstances.Store.(agentoutput.Reader); ok {
			reader = candidate
		}
	}
	if reader == nil {
		h.respondError(c, 503, errors.New("agent deliveries unavailable"))
		return
	}
	limit, err := strconv.Atoi(c.DefaultQuery(limitKey, "50"))
	if err != nil || limit < 1 || limit > 100 {
		h.respondError(c, 422, agentoutput.ErrFilter)
		return
	}
	page, err := reader.ListAgentDeliveries(c.Request.Context(), agentoutput.Query{
		ProfileID: scope.ProfileID, WorkspaceIDs: workspaces, Agent: c.Param("name"),
		Kind: c.Query("kind"), Proof: c.Query("proof"), Since: c.Query(sinceQueryKey), Until: c.Query(untilQueryKey),
		Cursor: c.Query("cursor"), Limit: limit,
	})
	if errors.Is(err, listcursor.ErrInvalid) || errors.Is(err, agentoutput.ErrFilter) {
		h.respondError(c, 422, err)
		return
	}
	if err != nil {
		h.respondError(c, 500, err)
		return
	}
	page.Labels = agentoutput.Labels(c.Query("locale"))
	c.JSON(200, page)
}
