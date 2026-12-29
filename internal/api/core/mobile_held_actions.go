package core

import (
	"context"
	"errors"
	"net/http"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/operations"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/tools"
	"github.com/gin-gonic/gin"
)

// Never treat a shell marker or an agent identity as the phone operator.
func (h *BaseHandlers) mobileActionOperator(c *gin.Context) bool {
	if !MobileRequest(c.Request.Context()) {
		return true
	}
	actor, ok := h.resolveApprovalCaller(c, "mobile.actions")
	if !ok {
		return false
	}
	if actor.agent || c.Query("profile") != "" || c.Query("all_profiles") != "" {
		h.instanceError(c, agentinstance.ErrForbidden)
		return false
	}
	return true
}

// Status also serves command palette and component requests. A phone may see only
// a held request whose session still belongs to its recorded instance.
func (h *BaseHandlers) mobileApprovalVisible(ctx context.Context, status *tools.ApprovalStatus) bool {
	if !MobileRequest(ctx) {
		return true
	}
	if !status.Origin.Held() || status.ProfileID != store.DefaultProfileID || status.SessionID == "" ||
		status.InstanceID == "" ||
		h.AgentInstances == nil ||
		h.AgentInstances.Store == nil ||
		h.AgentInstances.Authority.Callers == nil {
		return false
	}
	owner, err := h.AgentInstances.Authority.Callers.InstanceCaller(ctx, status.SessionID)
	if err != nil || owner.InstanceID != status.InstanceID || owner.ProfileID != status.ProfileID {
		return false
	}
	instance, err := h.AgentInstances.Store.Get(ctx, status.InstanceID)
	return err == nil && instance.ID == status.InstanceID && instance.ProfileID == status.ProfileID &&
		instance.ArchivedAt == nil
}

type mobileOperationReader interface {
	ListMobileUncertain(context.Context, string, string) ([]operations.Operation, error)
}

// The phone can see unresolved effects across its default profile, not an agent catalog.
func (h *BaseHandlers) listMobileOperations(c *gin.Context) {
	if !h.mobileActionOperator(c) {
		return
	}
	if c.Query("state") != string(operations.Uncertain) {
		h.instanceError(c, agentinstance.ErrForbidden)
		return
	}
	if h.AgentInstances == nil {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("operations are unavailable"))
		return
	}
	reader, ok := h.AgentInstances.Operations.(mobileOperationReader)
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("operations are unavailable"))
		return
	}
	id := c.Param("id")
	if id == "@all" {
		scope, err := h.resolveProfileReadScope(c)
		if err != nil {
			h.respondProfileReadScopeError(c, err)
			return
		}
		if scope.AllProfiles || scope.ProfileID != store.DefaultProfileID {
			h.instanceError(c, agentinstance.ErrForbidden)
			return
		}
		id = ""
	} else {
		owner, ok := h.instanceTarget(c, "reports")
		if !ok {
			return
		}
		if owner.ID != id || id == "" || owner.ProfileID != store.DefaultProfileID || owner.ArchivedAt != nil {
			h.instanceError(c, agentinstance.ErrNotFound)
			return
		}
	}
	rows, err := reader.ListMobileUncertain(c.Request.Context(), store.DefaultProfileID, id)
	if err != nil {
		h.operationError(c, err)
		return
	}
	out := contract.AgentInstanceOperationsResponse{Operations: make([]contract.ExternalOperation, 0, len(rows))}
	for _, row := range rows {
		if row.State != operations.Uncertain || row.InstanceID == "" || (id != "" && row.InstanceID != id) {
			h.instanceError(c, agentinstance.ErrForbidden)
			return
		}
		out.Operations = append(out.Operations, externalOperation(row))
	}
	c.JSON(http.StatusOK, out)
}
