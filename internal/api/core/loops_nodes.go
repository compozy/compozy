package core

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/gin-gonic/gin"
)

const (
	loopActionCancel      = "loop_cancel"
	loopActionNodePause   = "loop_node_pause"
	loopActionNodeResume  = "loop_node_resume"
	loopActionNodeCancel  = "loop_node_cancel"
	loopActionNodeList    = "loop_node_list"
	loopActionNodeRequeue = "loop_node_requeue"
)

// CancelLoopRun immediately fences and terminalizes one run.
func (h *BaseHandlers) CancelLoopRun(c *gin.Context) {
	h.mutateLoopLifecycle(c, loopActionCancel, func(service LoopService) (contract.LoopMutationResponse, error) {
		actor, err := h.actorContextForWorkspace(c, loopActionCancel, c.Param("workspace_id"))
		if err != nil {
			return contract.LoopMutationResponse{}, err
		}
		return service.CancelLoopRun(c.Request.Context(), c.Param("workspace_id"), c.Param("run_id"), actor)
	})
}

// PauseLoopNode parks one authored node.
func (h *BaseHandlers) PauseLoopNode(c *gin.Context) {
	var req contract.LoopNodePauseRequest
	if err := decodeOptionalJSON(c, &req); err != nil {
		h.respondLoopError(c, fmt.Errorf("%w: decode node pause request: %v", looppkg.ErrValidation, err))
		return
	}
	h.mutateLoopNode(c, loopActionNodePause, func(
		service LoopService,
	) (contract.LoopMutationResponse, error) {
		actor, err := h.actorContextForWorkspace(c, loopActionNodePause, c.Param("workspace_id"))
		if err != nil {
			return contract.LoopMutationResponse{}, err
		}
		return service.PauseLoopNode(
			c.Request.Context(), c.Param("workspace_id"), c.Param("run_id"), c.Param("node_id"), req, actor,
		)
	})
}

// ResumeLoopNode releases one node pause or admits a manual wait payload.
func (h *BaseHandlers) ResumeLoopNode(c *gin.Context) {
	var req contract.LoopNodeResumeRequest
	if err := decodeOptionalJSON(c, &req); err != nil {
		h.respondLoopError(c, fmt.Errorf("%w: decode node resume request: %v", looppkg.ErrValidation, err))
		return
	}
	h.mutateLoopNode(c, loopActionNodeResume, func(
		service LoopService,
	) (contract.LoopMutationResponse, error) {
		actor, err := h.actorContextForWorkspace(c, loopActionNodeResume, c.Param("workspace_id"))
		if err != nil {
			return contract.LoopMutationResponse{}, err
		}
		return service.ResumeLoopNode(
			c.Request.Context(), c.Param("workspace_id"), c.Param("run_id"), c.Param("node_id"), req, actor,
		)
	})
}

// CancelLoopNode immediately fences one authored node.
func (h *BaseHandlers) CancelLoopNode(c *gin.Context) {
	h.mutateLoopNodeRequest(c, loopActionNodeCancel, func(
		service LoopService,
		req contract.LoopNodeMutationRequest,
	) (contract.LoopMutationResponse, error) {
		actor, err := h.actorContextForWorkspace(c, loopActionNodeCancel, c.Param("workspace_id"))
		if err != nil {
			return contract.LoopMutationResponse{}, err
		}
		return service.CancelLoopNode(
			c.Request.Context(), c.Param("workspace_id"), c.Param("run_id"), c.Param("node_id"), req, actor,
		)
	})
}

// RequeueLoopNode clears one quarantine and reserves the next generation.
func (h *BaseHandlers) RequeueLoopNode(c *gin.Context) {
	h.mutateLoopNodeRequest(c, loopActionNodeRequeue, func(
		service LoopService,
		req contract.LoopNodeMutationRequest,
	) (contract.LoopMutationResponse, error) {
		actor, err := h.actorContextForWorkspace(c, loopActionNodeRequeue, c.Param("workspace_id"))
		if err != nil {
			return contract.LoopMutationResponse{}, err
		}
		return service.RequeueLoopNode(
			c.Request.Context(), c.Param("workspace_id"), c.Param("run_id"), c.Param("node_id"), req, actor,
		)
	})
}

// ListLoopNodes returns one stable workspace or aggregate node-state page.
func (h *BaseHandlers) ListLoopNodes(c *gin.Context) {
	service, ok := h.requireLoopService(c)
	if !ok {
		return
	}
	breadth, ok := h.loopListBreadth(c)
	if !ok {
		return
	}
	readScope, err := h.resolveProfileReadScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	if !breadth.AllWorkspaces {
		if _, err := h.actorContextForWorkspace(c, loopActionNodeList, breadth.WorkspaceID); err != nil {
			h.respondLoopError(c, err)
			return
		}
	}
	query, err := ParseLoopNodeListQuery(c)
	if err != nil {
		h.respondLoopError(c, fmt.Errorf("%w: loop node inventory query: %v", looppkg.ErrValidation, err))
		return
	}
	query.AllWorkspaces = breadth.AllWorkspaces
	query.WorkspaceIDs = breadth.WorkspaceIDs
	query.ReadScope = readScope
	if strings.TrimSpace(query.RunID) != "" && !breadth.AllWorkspaces &&
		!h.requireLoopRunProfileByID(c, service, query.RunID, false) {
		return
	}
	response, err := service.ListLoopNodes(c.Request.Context(), breadth.WorkspaceID, query)
	if err != nil {
		h.respondLoopError(c, err)
		return
	}
	if breadth.AllWorkspaces {
		logLoopAggregate(c, len(response.Items))
	}
	c.JSON(http.StatusOK, response)
}

// ParseLoopNodeListQuery parses shared HTTP and UDS inventory filters.
func ParseLoopNodeListQuery(c *gin.Context) (LoopNodeListQuery, error) {
	limit, err := ParseOptionalInt(c.Query("limit"))
	if err != nil {
		return LoopNodeListQuery{}, err
	}
	attentionOnly, err := ParseOptionalBool(c.Query("attention"))
	if err != nil {
		return LoopNodeListQuery{}, err
	}
	state := strings.TrimSpace(c.Query("state"))
	if attentionOnly {
		if state != "" && state != string(looppkg.NodeInventoryAttention) {
			return LoopNodeListQuery{}, fmt.Errorf(
				"attention=true cannot be combined with state=%q",
				state,
			)
		}
		state = string(looppkg.NodeInventoryAttention)
	}
	return LoopNodeListQuery{
		State:    state,
		LoopName: strings.TrimSpace(c.Query("loop")),
		RunID:    strings.TrimSpace(c.Query("run_id")),
		Cursor:   strings.TrimSpace(c.Query("cursor")),
		Limit:    limit,
	}, nil
}

func (h *BaseHandlers) mutateLoopNodeRequest(
	c *gin.Context,
	action string,
	mutate func(LoopService, contract.LoopNodeMutationRequest) (contract.LoopMutationResponse, error),
) {
	var req contract.LoopNodeMutationRequest
	if err := decodeOptionalJSON(c, &req); err != nil {
		h.respondLoopError(c, fmt.Errorf("%w: decode %s request: %v", looppkg.ErrValidation, action, err))
		return
	}
	h.mutateLoopNode(c, action, func(service LoopService) (contract.LoopMutationResponse, error) {
		return mutate(service, req)
	})
}

func (h *BaseHandlers) mutateLoopNode(
	c *gin.Context,
	action string,
	mutate func(LoopService) (contract.LoopMutationResponse, error),
) {
	h.mutateLoopLifecycle(c, action, mutate)
}

func (h *BaseHandlers) mutateLoopLifecycle(
	c *gin.Context,
	_ string,
	mutate func(LoopService) (contract.LoopMutationResponse, error),
) {
	service, ok := h.requireLoopService(c)
	if !ok {
		return
	}
	if !h.requireLoopRunProfile(c, service, true) {
		return
	}
	response, err := mutate(service)
	if err != nil {
		h.respondLoopError(c, err)
		return
	}
	c.JSON(http.StatusOK, response)
}
