package core

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/store"
	"github.com/gin-gonic/gin"
)

const (
	instanceOperator = "operator"
	ProposalPick     = "pick"
	ProposalDismiss  = dismissAction
	ProposalSnooze   = "snooze"
	ProposalUnsnooze = "unsnooze"
)

func (h *BaseHandlers) PickAgentInstanceProposal(c *gin.Context) { h.changeProposal(c, ProposalPick) }
func (h *BaseHandlers) DismissAgentInstanceProposal(c *gin.Context) {
	h.changeProposal(c, ProposalDismiss)
}
func (h *BaseHandlers) SnoozeAgentInstanceProposal(c *gin.Context) {
	h.changeProposal(c, ProposalSnooze)
}
func (h *BaseHandlers) UnsnoozeAgentInstanceProposal(c *gin.Context) {
	h.changeProposal(c, ProposalUnsnooze)
}

func proposalOperatorError(verb string) error {
	if verb == ProposalPick {
		return agentinstance.ErrProposalPickOperatorOnly
	}
	return agentinstance.ErrDispositionOperatorOnly
}

func (h *BaseHandlers) changeProposal(c *gin.Context, verb string) {
	if hasAgentCallerIdentityCredentials(agentCallerCredentialsFromRequest(c)) {
		c.JSON(
			http.StatusForbidden,
			contract.ErrorPayload{
				Code:  proposalOperatorError(verb).Error(),
				Error: "Only the operator can change a proposal.",
			},
		)
		return
	}
	instance, ok := h.instanceTarget(c, "reports")
	if !ok {
		return
	}
	var request contract.AgentInstanceSnoozeRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		cause := agentinstance.ErrProposalRange
		if verb == ProposalSnooze && request.Proposal != nil {
			cause = agentinstance.ErrInvalidSnoozeTime
		}
		c.JSON(http.StatusUnprocessableEntity, contract.ErrorPayload{Code: cause.Error(), Error: cause.Error()})
		return
	}
	result, err := h.AgentInstances.ChangeProposal(
		c.Request.Context(),
		instance,
		verb,
		c.Param("report_id"),
		request.Proposal,
		request.Until,
	)
	if err != nil {
		h.proposalMutationError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

func (h *BaseHandlers) proposalMutationError(c *gin.Context, err error) {
	if status, code := ProposalError(err); status != 0 {
		c.JSON(status, contract.ErrorPayload{Code: code, Error: code})
		return
	}
	h.respondError(c, http.StatusInternalServerError, err)
}

var errProposalsUnavailable = errors.New("proposal_storage_unavailable")

// ChangeProposal serves an operator after the transport authorizes the instance and profile.
func (api *AgentInstanceAPI) ChangeProposal(
	ctx context.Context,
	instance agentinstance.Instance,
	verb, report string,
	proposal *int,
	until string,
) (any, error) {
	if proposal == nil || *proposal < 0 {
		return nil, agentinstance.ErrProposalRange
	}
	if verb == ProposalPick {
		return api.pickProposal(ctx, instance.ID, report, *proposal)
	}
	storage, ok := api.Store.(agentinstance.ProposalDispositionStore)
	if !ok {
		return nil, errProposalsUnavailable
	}
	req := agentinstance.ProposalDispositionRequest{
		InstanceID: instance.ID, ReportID: report, ProposalIndex: *proposal, Actor: instanceOperator,
	}
	switch verb {
	case ProposalUnsnooze:
		cleared, err := storage.ClearProposalSnooze(ctx, instance.ID, report, *proposal)
		if err != nil {
			return nil, err
		}
		if cleared {
			api.publishDisposition(ctx, instance, req, "cleared")
		}
		return contract.AgentInstanceUnsnoozeResponse{Cleared: cleared}, nil
	case ProposalDismiss:
		req.State = agentinstance.ProposalDispositionDismissed
	case ProposalSnooze:
		at, err := time.Parse(time.RFC3339Nano, until)
		if err != nil {
			return nil, agentinstance.ErrInvalidSnoozeTime
		}
		req.SnoozedUntil = new(at.UTC())
		req.State = agentinstance.ProposalDispositionSnoozed
	default:
		return nil, errors.New("unknown proposal operation")
	}
	d, err := storage.SetProposalDisposition(ctx, req)
	if err != nil {
		return nil, err
	}
	api.publishDisposition(ctx, instance, req, string(d.State))
	return contract.AgentInstanceDispositionResponse{Disposition: d}, nil
}

func (api *AgentInstanceAPI) publishDisposition(
	ctx context.Context,
	instance agentinstance.Instance,
	req agentinstance.ProposalDispositionRequest,
	state string,
) {
	slog.InfoContext(ctx, "instance.proposal.disposition", "instance_id", instance.ID, "report_id", req.ReportID,
		"proposal_index", req.ProposalIndex, "state", state, "snoozed_until", req.SnoozedUntil)
	if api.AfterDisposition != nil {
		api.AfterDisposition(instance)
	}
}

func (api *AgentInstanceAPI) pickProposal(
	ctx context.Context,
	id, report string,
	index int,
) (contract.AgentInstancePickResponse, error) {
	var response contract.AgentInstancePickResponse
	storage, ok := api.Store.(agentinstance.PickStore)
	if !ok {
		return response, errProposalsUnavailable
	}
	var actions []agentinstance.ActionSnapshot
	if api.PickActions != nil {
		var err error
		actions, err = api.PickActions(ctx, id)
		if err != nil {
			return response, err
		}
	}
	pick, err := storage.PickProposal(ctx, agentinstance.PickRequest{
		Actions:       actions,
		InstanceID:    id,
		ReportID:      report,
		ProposalIndex: index,
		Actor:         instanceOperator,
		QueueCap:      api.QueueCap,
	})
	if err != nil {
		return response, err
	}
	if api.AfterPicks != nil {
		if err := api.AfterPicks(context.WithoutCancel(ctx), id, []agentinstance.Pick{pick}); err != nil {
			slog.WarnContext(
				ctx,
				"agent.instance.pick.effects_failed",
				"instance_id",
				id,
				"report_id",
				pick.ReportID,
				"error",
				err,
			)
		}
	}
	response.Pick = pick
	return response, nil
}

// ProposalError keeps the native and HTTP/UDS error contracts identical.
func ProposalError(err error) (int, string) {
	for _, mapping := range []struct {
		cause  error
		status int
	}{
		{agentinstance.ErrProposalPickOperatorOnly, 403},
		{agentinstance.ErrDispositionOperatorOnly, 403},
		{agentinstance.ErrNotFound, 404},
		{agentinstance.ErrReportNotFound, 404},
		{agentinstance.ErrProposalRange, 422},
		{agentinstance.ErrReportNotProposal, 422},
		{agentinstance.ErrNotActionProposal, 422},
		{agentinstance.ErrNotDispositionTracked, 422},
		{agentinstance.ErrInvalidSnoozeTime, 422},
		{agentinstance.ErrAlreadyPicked, 409},
		{agentinstance.ErrAlreadyDismissed, 409},
		{agentinstance.ErrInstanceNotActive, 409},
		{agentinstance.ErrNoMainSession, 409},
		{errProposalsUnavailable, 503},
	} {
		if errors.Is(err, mapping.cause) {
			return mapping.status, mapping.cause.Error()
		}
	}
	if errors.Is(err, store.ErrSessionInputQueueFull) {
		return 409, "session_input_queue_full"
	}
	return 0, ""
}
