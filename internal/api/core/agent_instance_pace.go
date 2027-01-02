package core

import (
	"context"
	"errors"
	"net/http"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/gin-gonic/gin"
)

var errPaceUnavailable = errors.New("proposal history is unavailable")

func (api *AgentInstanceAPI) ProposalKinds(
	ctx context.Context,
	id string,
) (contract.AgentInstanceProposalKindsResponse, error) {
	var result contract.AgentInstanceProposalKindsResponse
	repo, ok := api.Store.(interface {
		agentinstance.ProposalPaceStore
		NoticeUsage(context.Context, string) (int, int, error)
	})
	if !ok {
		return result, errPaceUnavailable
	}
	kinds, err := repo.ProposalKinds(ctx, id)
	if err != nil {
		return result, err
	}
	result.Kinds = kinds
	result.NoticesToday, result.NoticesPerDay, err = repo.NoticeUsage(ctx, id)
	return result, err
}

func (h *BaseHandlers) AgentInstanceProposalKinds(c *gin.Context) {
	release := c.Request.Method == http.MethodPost
	if release && !projectOperator(c) {
		c.JSON(
			http.StatusForbidden,
			contract.ErrorPayload{Code: personOnlyErrorCode, Error: "Only the operator can release a proposal kind."},
		)
		return
	}
	instance, ok := h.instanceTarget(c, "reports")
	if !ok {
		return
	}
	ctx := c.Request.Context()
	if release {
		repo, ok := h.AgentInstances.Store.(agentinstance.ProposalPaceStore)
		if !ok {
			h.respondError(c, http.StatusServiceUnavailable, errPaceUnavailable)
			return
		}
		if err := repo.ReleaseProposalKind(ctx, instance.ID, c.Param("kind")); err != nil {
			h.proposalMutationError(c, err)
			return
		}
	}
	result, err := h.AgentInstances.ProposalKinds(ctx, instance.ID)
	if err != nil {
		h.instanceError(c, err)
		return
	}
	if projectOperator(c) && h.AgentInstances.RoutineModel != nil {
		result.RoutineModel = h.AgentInstances.RoutineModel(ctx, instance)
	}
	c.JSON(http.StatusOK, result)
}
