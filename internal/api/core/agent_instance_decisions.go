package core

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/compozy/compozy/internal/actiongate"
	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/gin-gonic/gin"
)

var errDecisionsUnavailable = errors.New("action decision storage is unavailable")

func (api *AgentInstanceAPI) Decisions(
	ctx context.Context,
	id, since, cursor string,
	limit int, withoutQuestion bool,
) (contract.AgentInstanceDecisionsResponse, error) {
	var result contract.AgentInstanceDecisionsResponse
	repo, ok := api.Store.(agentinstance.DecisionStore)
	if !ok {
		return result, errDecisionsUnavailable
	}
	if limit == 0 {
		limit = 50
	}
	query := agentinstance.DecisionQuery{InstanceID: id, Cursor: cursor, Limit: limit, WithoutQuestion: withoutQuestion}
	if since != "" {
		at, err := time.Parse(time.RFC3339Nano, since)
		if err != nil {
			return result, agentinstance.ErrDecisionQuery
		}
		query.Since = at
	}
	rows, next, err := repo.ActionDecisions(ctx, query)
	result.Decisions, result.NextCursor = rows, next
	return result, err
}

func (h *BaseHandlers) ListAgentInstanceDecisions(c *gin.Context) {
	instance, ok := h.instanceTarget(c, "reports")
	if !ok {
		return
	}
	limit, err := strconv.Atoi(c.DefaultQuery("limit", "50"))
	if err != nil || limit < 1 || limit > 100 {
		h.respondError(c, http.StatusUnprocessableEntity, agentinstance.ErrDecisionQuery)
		return
	}
	withoutQuestion, err := strconv.ParseBool(c.DefaultQuery("without_question", "false"))
	if err != nil {
		h.respondError(c, http.StatusUnprocessableEntity, agentinstance.ErrDecisionQuery)
		return
	}
	result, err := h.AgentInstances.Decisions(
		c.Request.Context(),
		instance.ID,
		c.Query("since"),
		c.Query("cursor"),
		limit, withoutQuestion,
	)
	if errors.Is(err, agentinstance.ErrDecisionQuery) {
		h.respondError(c, http.StatusUnprocessableEntity, err)
		return
	}
	if err != nil {
		h.instanceError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

func (api *AgentInstanceAPI) AlwaysAsk(
	ctx context.Context,
	id string,
) (contract.AgentInstanceAlwaysAskResponse, error) {
	var result contract.AgentInstanceAlwaysAskResponse
	repo, ok := api.Store.(agentinstance.DecisionStore)
	if !ok {
		return result, errDecisionsUnavailable
	}
	subjects, err := repo.AlwaysAskSubjects(ctx, id)
	result.Subjects = append([]string{}, subjects...)
	return result, err
}

func (h *BaseHandlers) AgentInstanceAlwaysAsk(c *gin.Context) {
	write := c.Request.Method != http.MethodGet
	if write && hasAgentCallerIdentityCredentials(agentCallerCredentialsFromRequest(c)) {
		c.JSON(
			http.StatusForbidden,
			contract.ErrorPayload{Code: "person_only", Error: "Only the operator can change an always-ask rule."},
		)
		return
	}
	instance, ok := h.instanceTarget(c, "reports")
	if !ok {
		return
	}
	ctx := c.Request.Context()
	if write {
		repo, ok := h.AgentInstances.Store.(agentinstance.DecisionStore)
		if !ok {
			h.respondError(c, http.StatusServiceUnavailable, errDecisionsUnavailable)
			return
		}
		var req contract.AgentInstanceAlwaysAskRequest
		if err := decodeStrictJSONBody(c, &req); err != nil || !actiongate.ValidSubject(req.Subject) {
			h.respondError(c, http.StatusUnprocessableEntity, errors.New("specify a tool ID or a command subject"))
			return
		}
		if err := repo.SetAlwaysAsk(ctx, instance.ID, req.Subject, c.Request.Method == http.MethodPut); err != nil {
			h.instanceError(c, err)
			return
		}
	}
	result, err := h.AgentInstances.AlwaysAsk(ctx, instance.ID)
	if err != nil {
		h.instanceError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}
