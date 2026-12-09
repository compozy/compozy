package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/api/contract"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/gin-gonic/gin"
)

const (
	loopActionBulkNodeRequeue = "loop_nodes_bulk_requeue"
	loopActionBulkNodeCancel  = "loop_nodes_bulk_cancel"
	loopActionBulkNodeAmend   = "loop_nodes_bulk_amend"
)

// LoopBulkQuarantineService exposes bulk quarantined-node repair operations by reason.
type LoopBulkQuarantineService interface {
	BulkRequeueLoopNodes(
		ctx context.Context,
		workspaceID string,
		runID string,
		req contract.LoopBulkNodeReasonRequest,
		actor actorpkg.Context,
	) (contract.LoopBulkNodeResponse, error)
	BulkCancelLoopNodes(
		ctx context.Context,
		workspaceID string,
		runID string,
		req contract.LoopBulkNodeReasonRequest,
		actor actorpkg.Context,
	) (contract.LoopBulkNodeResponse, error)
	BulkAmendLoopNodes(
		ctx context.Context,
		workspaceID string,
		runID string,
		req contract.LoopBulkNodeAmendRequest,
		actor actorpkg.Context,
	) (contract.LoopBulkNodeResponse, error)
}

// BulkRequeueLoopNodes requeues quarantined nodes matching a quarantine reason.
func (h *BaseHandlers) BulkRequeueLoopNodes(c *gin.Context) {
	var req contract.LoopBulkNodeReasonRequest
	if err := decodeStrictLoopJSONBody(c, &req); err != nil {
		h.respondLoopError(c, fmt.Errorf("%w: decode bulk requeue request: %v", looppkg.ErrValidation, err))
		return
	}
	if err := validateBulkNodeIDsFilter(req.NodeIDs); err != nil {
		h.respondLoopError(c, err)
		return
	}
	h.runLoopBulkQuarantine(c, loopActionBulkNodeRequeue, func(
		bulk LoopBulkQuarantineService,
		workspaceID string,
		runID string,
		actor actorpkg.Context,
	) (contract.LoopBulkNodeResponse, error) {
		return bulk.BulkRequeueLoopNodes(c.Request.Context(), workspaceID, runID, req, actor)
	})
}

// BulkCancelLoopNodes cancels quarantined nodes matching a quarantine reason.
func (h *BaseHandlers) BulkCancelLoopNodes(c *gin.Context) {
	var req contract.LoopBulkNodeReasonRequest
	if err := decodeStrictLoopJSONBody(c, &req); err != nil {
		h.respondLoopError(c, fmt.Errorf("%w: decode bulk cancel request: %v", looppkg.ErrValidation, err))
		return
	}
	if err := validateBulkNodeIDsFilter(req.NodeIDs); err != nil {
		h.respondLoopError(c, err)
		return
	}
	h.runLoopBulkQuarantine(c, loopActionBulkNodeCancel, func(
		bulk LoopBulkQuarantineService,
		workspaceID string,
		runID string,
		actor actorpkg.Context,
	) (contract.LoopBulkNodeResponse, error) {
		return bulk.BulkCancelLoopNodes(c.Request.Context(), workspaceID, runID, req, actor)
	})
}

// BulkAmendLoopNodes amends watch/wait subscriptions on quarantined nodes matching a quarantine reason.
func (h *BaseHandlers) BulkAmendLoopNodes(c *gin.Context) {
	var req contract.LoopBulkNodeAmendRequest
	if err := decodeStrictLoopJSONBody(c, &req); err != nil {
		h.respondLoopError(c, fmt.Errorf("%w: decode bulk amend request: %v", looppkg.ErrValidation, err))
		return
	}
	if err := validateBulkNodeIDsFilter(req.NodeIDs); err != nil {
		h.respondLoopError(c, err)
		return
	}
	h.runLoopBulkQuarantine(c, loopActionBulkNodeAmend, func(
		bulk LoopBulkQuarantineService,
		workspaceID string,
		runID string,
		actor actorpkg.Context,
	) (contract.LoopBulkNodeResponse, error) {
		return bulk.BulkAmendLoopNodes(c.Request.Context(), workspaceID, runID, req, actor)
	})
}

func validateBulkNodeIDsFilter(nodeIDs []string) error {
	if nodeIDs == nil {
		return nil
	}
	if len(nodeIDs) == 0 {
		return fmt.Errorf("%w: node_ids must not be empty when specified", looppkg.ErrValidation)
	}
	for _, raw := range nodeIDs {
		if strings.TrimSpace(raw) == "" {
			return fmt.Errorf("%w: node_ids entries must be non-empty", looppkg.ErrValidation)
		}
	}
	return nil
}

func (h *BaseHandlers) runLoopBulkQuarantine(
	c *gin.Context,
	action string,
	run func(LoopBulkQuarantineService, string, string, actorpkg.Context) (contract.LoopBulkNodeResponse, error),
) {
	service, ok := h.requireLoopService(c)
	if !ok {
		return
	}
	if !h.requireLoopRunProfile(c, service, true) {
		return
	}
	bulk, ok := service.(LoopBulkQuarantineService)
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("loop bulk quarantine service is unavailable"))
		return
	}
	workspaceID := c.Param("workspace_id")
	actor, err := h.actorContextForWorkspace(c, action, workspaceID)
	if err != nil {
		h.respondLoopError(c, err)
		return
	}
	response, err := run(bulk, workspaceID, c.Param("run_id"), actor)
	if err != nil {
		h.respondLoopError(c, err)
		return
	}
	c.JSON(http.StatusOK, response)
}
