package core

import (
	"context"
	"net/http"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/gin-gonic/gin"
)

type monthlyBudgetStore interface {
	MonthlyBudget(context.Context, string, string) (agentinstance.MonthlyBudgetStatus, error)
	SetMonthlyBudget(context.Context, string, string, agentinstance.MonthlyBudgetLimits) error
	ResumeMonthlyBudget(context.Context, string, string) error
}

const errMonthlyBudgetOperator = responseMessageError("Only the operator can change or resume a monthly budget.")

func monthlyBudgetPayload(status agentinstance.MonthlyBudgetStatus) contract.AgentInstanceMonthlyBudget {
	return contract.AgentInstanceMonthlyBudget{
		Tokens: status.Limits.Tokens, USD: status.Limits.USD, Month: status.Month,
		UsedTokens: status.UsedTokens, UsedUSD: status.UsedUSD, HasUnpricedUsage: status.HasUnpricedUsage,
		Paused: status.Paused, Resumed: status.Resumed, Notified: status.Notified,
	}
}

func (api *AgentInstanceAPI) populateMonthlyBudget(
	ctx context.Context,
	instance agentinstance.Instance,
	payload *contract.AgentInstancePayload,
	globals map[string]agentinstance.MonthlyBudgetStatus,
) error {
	repo, ok := api.Store.(monthlyBudgetStore)
	if !ok || instance.ArchivedAt != nil {
		return nil
	}
	local, err := repo.MonthlyBudget(ctx, instance.ProfileID, instance.ID)
	if err != nil {
		return err
	}
	global, loaded := globals[instance.ProfileID]
	if !loaded {
		global, err = repo.MonthlyBudget(ctx, instance.ProfileID, agentinstance.GlobalBudgetScope)
		if err != nil {
			return err
		}
		if globals != nil {
			globals[instance.ProfileID] = global
		}
	}
	if local.Paused || local.Limits.Enabled() || local.Resumed && global.Paused {
		payload.MonthlyBudget = new(monthlyBudgetPayload(local))
	}
	if global.Paused || global.Limits.Enabled() {
		payload.GlobalMonthlyBudget = new(monthlyBudgetPayload(global))
	}
	return nil
}

func (h *BaseHandlers) monthlyBudgetOperator(c *gin.Context) (monthlyBudgetStore, bool) {
	if !projectOperator(c) {
		h.instanceError(c, errMonthlyBudgetOperator)
		return nil, false
	}
	if h.AgentInstances != nil {
		if repo, ok := h.AgentInstances.Store.(monthlyBudgetStore); ok {
			return repo, true
		}
	}
	h.respondError(c, http.StatusServiceUnavailable, responseMessageError("The monthly budget service is unavailable."))
	return nil, false
}

func (api *AgentInstanceAPI) commitMonthlyBudget(
	ctx context.Context,
	scope string,
	recoverUsage bool,
	commit func(context.Context) error,
) error {
	if api.WithDailyBudgetUpdate != nil {
		return api.WithDailyBudgetUpdate(ctx, scope, recoverUsage, commit)
	}
	return commit(ctx)
}

func (h *BaseHandlers) updateAgentInstanceMonthlyBudget(
	c *gin.Context,
	input contract.AgentInstanceMonthlyBudgetInput,
) {
	repo, ok := h.monthlyBudgetOperator(c)
	if !ok {
		return
	}
	limits := agentinstance.MonthlyBudgetLimits{Tokens: input.Tokens, USD: input.USD}
	if err := limits.Validate(); err != nil {
		h.respondError(c, http.StatusUnprocessableEntity, err)
		return
	}
	instance, ok := h.instanceTarget(c, "budget_update")
	if !ok {
		return
	}
	ctx := c.Request.Context()
	err := h.AgentInstances.commitMonthlyBudget(ctx, instance.ID, limits.Enabled(), func(ctx context.Context) error {
		return repo.SetMonthlyBudget(ctx, instance.ProfileID, instance.ID, limits)
	})
	if err != nil {
		h.instanceError(c, err)
		return
	}
	instance, err = h.AgentInstances.Store.Get(ctx, instance.ID)
	if err != nil {
		h.instanceError(c, err)
		return
	}
	if h.AgentInstances.AfterDisposition != nil {
		h.AgentInstances.AfterDisposition(instance)
	}
	payload, err := h.AgentInstances.Payload(ctx, instance)
	if err != nil {
		h.instanceError(c, err)
		return
	}
	c.JSON(http.StatusOK, contract.AgentInstanceResponse{Instance: payload})
}

// Monthly holds stop autonomous turns without changing the operator's active session.
func (h *BaseHandlers) resumeWithMonthlyBudget(
	ctx context.Context,
	c *gin.Context,
	instance agentinstance.Instance,
	actor workspaceaccess.ActorRef,
) (agentinstance.Instance, error) {
	api := h.AgentInstances
	repo, ok := api.Store.(monthlyBudgetStore)
	if !ok || instance.State != queryFilterActiveValue || instance.ArchivedAt != nil {
		return api.Service.Resume(ctx, instance.ID, actor)
	}
	var limits contract.AgentInstancePayload
	if err := api.populateMonthlyBudget(ctx, instance, &limits, nil); err != nil {
		return instance, err
	}
	local, global := limits.MonthlyBudget, limits.GlobalMonthlyBudget
	paused := local != nil && local.Paused || global != nil && global.Paused && (local == nil || !local.Resumed)
	if !paused {
		return api.Service.Resume(ctx, instance.ID, actor)
	}
	if !projectOperator(c) {
		return instance, errMonthlyBudgetOperator
	}
	err := api.commitMonthlyBudget(ctx, instance.ID, true, func(ctx context.Context) error {
		return repo.ResumeMonthlyBudget(ctx, instance.ProfileID, instance.ID)
	})
	if err == nil && api.AfterMonthlyResume != nil {
		return instance, api.AfterMonthlyResume(ctx, instance.ProfileID, instance.ID)
	}
	if err == nil && api.AfterDisposition != nil {
		api.AfterDisposition(instance)
	}
	return instance, err
}

func (h *BaseHandlers) ResumeGlobalMonthlyBudget(c *gin.Context) {
	repo, ok := h.monthlyBudgetOperator(c)
	if !ok {
		return
	}
	scope, err := h.resolveProfileMutationScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	ctx := c.Request.Context()
	err = h.AgentInstances.commitMonthlyBudget(
		ctx,
		agentinstance.GlobalBudgetScope,
		false,
		func(ctx context.Context) error {
			return repo.ResumeMonthlyBudget(ctx, scope.ProfileID, agentinstance.GlobalBudgetScope)
		},
	)
	if err != nil {
		h.instanceError(c, err)
		return
	}
	if h.AgentInstances.AfterMonthlyResume != nil {
		if err := h.AgentInstances.AfterMonthlyResume(
			ctx,
			scope.ProfileID,
			agentinstance.GlobalBudgetScope,
		); err != nil {
			h.instanceError(c, err)
			return
		}
	}
	status, err := repo.MonthlyBudget(ctx, scope.ProfileID, agentinstance.GlobalBudgetScope)
	if err != nil {
		h.instanceError(c, err)
		return
	}
	c.JSON(http.StatusOK, contract.GlobalMonthlyBudgetResponse{GlobalMonthlyBudget: monthlyBudgetPayload(status)})
}
