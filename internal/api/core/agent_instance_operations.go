package core

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/operations"
	"github.com/compozy/compozy/internal/store"
	"github.com/gin-gonic/gin"
)

type OperationStore interface {
	List(context.Context, string, operations.State) ([]operations.Operation, error)
	Get(context.Context, string) (operations.Operation, error)
	Resolve(context.Context, string, operations.Proof) error
}

var ErrOperationState = errors.New("invalid operation state")

func externalOperation(o operations.Operation) contract.ExternalOperation {
	payload := contract.ExternalOperation{
		WorkspaceID: o.WorkspaceID,
		ID:          o.ID,
		InstanceID:  o.InstanceID,
		SessionID:   o.SessionID,
		ToolID:      o.ToolID,
		ApprovalID:  o.ApprovalID,
		State:       string(o.State),
		ReadTool:    o.ReadTool,
		CreatedAt:   o.CreatedAt,
		Target:      diagnostics.RedactAndBound(o.Target, 256),
		Content:     diagnostics.RedactAndBound(o.Content, 160),
	}
	if !o.SentAt.IsZero() {
		payload.SentAt = &o.SentAt
	}
	if !o.FinishedAt.IsZero() {
		payload.FinishedAt = &o.FinishedAt
	}
	if o.Resolution != nil {
		payload.Sent = &o.Resolution.Sent
		payload.ResolvedBy = o.Resolution.By
	}
	return payload
}

func (api *AgentInstanceAPI) ListOperations(
	ctx context.Context,
	instanceID, state string,
) (contract.AgentInstanceOperationsResponse, error) {
	out := contract.AgentInstanceOperationsResponse{Operations: []contract.ExternalOperation{}}
	switch operations.State(state) {
	case "",
		operations.Prepared,
		operations.Sent,
		operations.Confirmed,
		operations.Failed,
		operations.Uncertain,
		operations.Resolved:
	default:
		return out, ErrOperationState
	}
	rows, err := api.Operations.List(ctx, instanceID, operations.State(state))
	if err != nil {
		return out, err
	}
	for _, row := range rows {
		if row.InstanceID != instanceID {
			return contract.AgentInstanceOperationsResponse{}, agentinstance.ErrForbidden
		}
		out.Operations = append(out.Operations, externalOperation(row))
	}
	return out, nil
}

func (api *AgentInstanceAPI) ResolveOperation(
	ctx context.Context,
	id string,
	p operations.Proof,
) (contract.ExternalOperation, error) {
	if err := api.Operations.Resolve(ctx, id, p); err != nil {
		return contract.ExternalOperation{}, err
	}
	op, err := api.Operations.Get(ctx, id)
	if err != nil {
		return contract.ExternalOperation{}, err
	}
	if op.InstanceID != p.InstanceID {
		return contract.ExternalOperation{}, agentinstance.ErrNotFound
	}
	return externalOperation(op), nil
}

func (h *BaseHandlers) ListAgentInstanceOperations(c *gin.Context) {
	if MobileRequest(c.Request.Context()) {
		h.listMobileOperations(c)
		return
	}
	i, ok := h.instanceTarget(c, "reports")
	if !ok {
		return
	}
	if h.AgentInstances.Operations == nil {
		h.respondError(c, 503, errors.New("operations are unavailable"))
		return
	}
	if _, ok := h.operationCaller(c, i.ID); !ok {
		return
	}
	out, err := h.AgentInstances.ListOperations(c.Request.Context(), i.ID, c.Query("state"))
	if errors.Is(err, ErrOperationState) {
		h.respondError(c, 400, err)
		return
	}
	if err != nil {
		h.instanceError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *BaseHandlers) ResolveAgentInstanceOperation(c *gin.Context) {
	ctx := c.Request.Context()
	instanceID, id := c.Param("id"), c.Param("operation_id")
	if h.AgentInstances == nil || h.AgentInstances.Operations == nil {
		h.respondError(c, 503, errors.New("operations are unavailable"))
		return
	}
	if !h.mobileActionOperator(c) {
		return
	}
	if MobileRequest(ctx) && (instanceID == "@operation" || instanceID == "@all") {
		h.instanceError(c, agentinstance.ErrNotFound)
		return
	}
	// The CLI can name an operation alone. Apply normal instance authorization to its actual owner.
	if instanceID == "@operation" {
		if _, ok := h.instanceActor(c); !ok {
			return
		}
		op, err := h.AgentInstances.Operations.Get(ctx, id)
		if err != nil {
			h.operationError(c, err)
			return
		}
		instanceID = op.InstanceID
	}
	i, ok := h.instanceByID(c, instanceID, "operation_resolve")
	if !ok {
		return
	}
	actor, ok := h.operationCaller(c, i.ID)
	if !ok {
		return
	}
	var req contract.ResolveOperationRequest
	if err := decodeStrictJSONBody(c, &req); err != nil || req.Sent == nil {
		h.respondError(c, 400, errors.New("specify sent as true or false"))
		return
	}
	proof := operations.Proof{InstanceID: i.ID, SessionID: actor.session.ID, Person: !actor.agent, Sent: *req.Sent}
	if MobileRequest(ctx) {
		if i.ProfileID != store.DefaultProfileID || i.ArchivedAt != nil || i.ID != instanceID {
			h.instanceError(c, agentinstance.ErrNotFound)
			return
		}
		proof.MobileProfileID = i.ProfileID
	}
	out, err := h.AgentInstances.ResolveOperation(ctx, id, proof)
	if err != nil {
		h.operationError(c, err)
		return
	}
	c.JSON(http.StatusOK, out)
}

func (h *BaseHandlers) operationCaller(c *gin.Context, instanceID string) (approvalCaller, bool) {
	actor, ok := h.resolveApprovalCaller(c, "instance.operations")
	if !ok || !actor.agent || hasAgentCallerIdentityCredentials(agentCallerCredentialsFromRequest(c)) {
		return actor, ok
	}
	// A shell marker may narrow access. It cannot confer operator authority.
	readers := h.AgentInstances.Authority.Callers
	if readers != nil && actor.session.ID != "" {
		owner, err := readers.OriginatingInstanceID(c.Request.Context(), actor.session.ID)
		if err == nil && owner == instanceID {
			return actor, true
		}
	}
	h.instanceError(c, agentinstance.ErrForbidden)
	return actor, false
}

func (h *BaseHandlers) operationError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, operations.ErrProofRequired):
		c.JSON(
			http.StatusBadRequest,
			contract.ErrorPayload{
				Code:  "operation_proof_required",
				Error: "Read the matching result from the same account or ask the operator.",
			},
		)
	case errors.Is(err, operations.ErrNotUncertain):
		c.JSON(
			http.StatusConflict,
			contract.ErrorPayload{Code: "operation_not_uncertain", Error: "Only uncertain operations can be resolved."},
		)
	case errors.Is(err, sql.ErrNoRows):
		h.instanceError(c, agentinstance.ErrNotFound)
	default:
		h.instanceError(c, err)
	}
}
