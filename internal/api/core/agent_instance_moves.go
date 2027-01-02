package core

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/instancemove"
	"github.com/compozy/compozy/internal/remotehost"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/gin-gonic/gin"
)

const (
	moveInvalidRequest = "invalid_request"
	instanceListVerb   = "list"
)

func (h *BaseHandlers) RegisterInstanceMoves(api gin.IRouter) {
	api.POST("/agent-instances/:id/computer-move/preflight", h.instanceMovePlan(false))
	api.POST("/agent-instances/:id/computer-move", h.instanceMovePlan(true))
	api.GET("/agent-instance-moves/:id", h.instanceMoveAction(statusKey))
	api.POST("/agent-instance-moves/:id/cancel", h.instanceMoveAction("cancel"))
	api.POST("/agent-instance-moves/:id/restore-here", h.instanceMoveAction("restore"))
}

func (h *BaseHandlers) instanceMoveOperator(c *gin.Context) bool {
	if !projectOperator(c) {
		c.AbortWithStatusJSON(http.StatusForbidden, contract.ErrorPayload{
			Code: personOnlyErrorCode, Error: "Only the operator can move or restore an agent.",
		})
		return false
	}
	// Also reject remote principals and app bearers before authentication on UDS.
	return h.moveOperator(c)
}

func (h *BaseHandlers) instanceMoveReady(c *gin.Context) bool {
	c.Header(cacheControlHeader, cacheControlNoStore)
	if h.AgentInstances != nil && h.AgentInstances.Moves != nil {
		return true
	}
	c.AbortWithStatusJSON(http.StatusServiceUnavailable, contract.ErrorPayload{
		Code: "move_target_not_admitting", Error: "Agent moves are unavailable."})
	return false
}

func (h *BaseHandlers) instanceMovePlan(start bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !h.instanceMoveReady(c) || start && !h.instanceMoveOperator(c) {
			return
		}
		instance, ok := h.instanceTarget(c, instanceListVerb)
		if !ok {
			return
		}
		var in contract.AgentInstanceMoveRequest
		if err := c.ShouldBindJSON(&in); err != nil {
			c.AbortWithStatusJSON(
				http.StatusBadRequest,
				contract.ErrorPayload{Code: moveInvalidRequest, Error: "Specify a target computer."},
			)
			return
		}
		ctx := c.Request.Context()
		result, err := h.AgentInstances.MovePlan(ctx, instance, in, start)
		if err != nil {
			respondInstanceMoveError(c, err, result.Blockers)
			return
		}
		status := http.StatusOK
		if start {
			status = http.StatusAccepted
		}
		c.JSON(status, result)
	}
}

func (a *AgentInstanceAPI) MovePlan(ctx context.Context, instance agentinstance.Instance,
	input contract.AgentInstanceMoveRequest, start bool) (contract.AgentInstanceMoveResponse, error) {
	if a.Moves == nil {
		return contract.AgentInstanceMoveResponse{}, &instancemove.Refusal{Code: instancemove.Unavailable}
	}
	t := &instancemove.Transfer{
		InstanceID: instance.ID,
		AgentName:  instance.AgentName,
		Generation: instance.OwnerGeneration,
		Source:     instancemove.Endpoint{ProfileID: instance.ProfileID, WorkspaceID: instance.WorkspaceID},
		Target: instancemove.Endpoint{
			ComputerID:  input.TargetComputerID,
			ProfileID:   input.TargetProfileID,
			WorkspaceID: input.TargetWorkspaceID,
		},
	}
	run := a.Moves.Preflight
	if start {
		run = a.Moves.Start
	}
	j, err := run(ctx, t)
	if j == nil {
		return contract.AgentInstanceMoveResponse{}, err
	}
	return a.MoveView(ctx, j), err
}

func (h *BaseHandlers) instanceMoveAction(op string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !h.instanceMoveReady(c) || op != statusKey && !h.instanceMoveOperator(c) {
			return
		}
		ctx, id := c.Request.Context(), c.Param("id")
		moves := h.AgentInstances.Moves
		j, err := moves.Store.ReadMove(ctx, id)
		if err != nil {
			respondInstanceMoveError(c, err, nil)
			return
		}
		if !h.authorizeMoveJournal(c, j) {
			return
		}
		switch op {
		case "cancel":
			j, err = moves.Cancel(ctx, id)
		case "restore":
			j, err = moves.Restore(ctx, id)
		}
		if err != nil {
			respondInstanceMoveError(c, err, nil)
			return
		}
		c.JSON(http.StatusOK, h.AgentInstances.MoveView(ctx, j))
	}
}

func (a *AgentInstanceAPI) MoveView(ctx context.Context, j *instancemove.Journal) contract.AgentInstanceMoveResponse {
	result := contract.AgentInstanceMoveResponse{
		MoveID:     j.MoveID,
		InstanceID: j.InstanceID,
		AgentName:  j.AgentName,
		Source:     j.Source,
		Target:     j.Target,
		Generation: j.Generation,
		Role:       j.Role,
		Phase:      j.Phase,
		Eligible:   j.Code == "" && len(j.Blockers) == 0,
		CanCancel:  j.CanCancel(),
		CanRetry:   j.CanRetry(),
		CanRestore: a.Moves.CanRestore(ctx, j),
		ErrorCode:  j.Code,
		Moves:      append([]instancemove.Item{}, j.Moves...),
		Missing:    append([]instancemove.Item{}, j.Missing...),
		Stays: append(
			[]instancemove.Item{},
			j.Stays...),
		Blockers: append([]instancemove.Item{}, j.Blockers...),
		Usage:    j.Usage,
	}
	if !j.CopyAt.IsZero() {
		result.CopyAt = j.CopyAt.UTC().Format(time.RFC3339Nano)
	}
	if j.Phase == instancemove.Completed {
		owner := j.Target
		if j.Restored {
			owner = j.Local()
		}
		result.OwnerComputerID, result.OwnerComputerName = owner.ComputerID, owner.ComputerName
	}
	if j.OwnerID != "" {
		result.OwnerComputerID, result.OwnerComputerName = j.OwnerID, j.OwnerName
	}
	return result
}

func (h *BaseHandlers) AgentMovePeer(op string) gin.HandlerFunc {
	return func(c *gin.Context) {
		p, remote := remotehost.PrincipalFromContext(c.Request.Context())
		if !remote || p.Browser {
			RespondRemoteError(c, remotehost.ErrRouteNotRemote)
			return
		}
		if !h.instanceMoveReady(c) {
			return
		}
		if c.GetHeader(instancemove.ProtocolHeader) != remoteproto.AgentInstanceMoveProtocol {
			respondInstanceMoveError(c, &instancemove.Refusal{Code: instancemove.Unsupported}, nil)
			return
		}
		reply, err := h.AgentInstances.Moves.Dispatch(c.Request.Context(), c.Param("id"), op, c.Request.Body)
		if err != nil {
			respondInstanceMoveError(c, err, nil)
			return
		}
		c.JSON(http.StatusOK, reply)
	}
}

func respondInstanceMoveError(c *gin.Context, err error, blockers []instancemove.Item) {
	code := instancemove.Code(err)
	status := http.StatusConflict
	switch code {
	case "move_not_found":
		status = http.StatusNotFound
	case moveInvalidRequest:
		status = http.StatusBadRequest
	case instancemove.Unavailable:
		status = http.StatusServiceUnavailable
	case "move_scope_missing", "move_requires_pro":
		status = http.StatusForbidden
	}
	payload := contract.ErrorPayload{Code: code, Error: "The agent move could not continue."}
	if code == instancemove.Lost {
		payload.Error = "Another computer owns this agent."
	}
	if failure, ok := errors.AsType[*instancemove.Refusal](err); ok && failure.ComputerID != "" {
		payload.Details = map[string]string{
			"owner_computer_id":   failure.ComputerID,
			"owner_computer_name": failure.ComputerName,
		}
	}
	c.AbortWithStatusJSON(status, struct {
		contract.ErrorPayload
		Blockers []instancemove.Item `json:"blockers,omitempty"`
	}{ErrorPayload: payload, Blockers: blockers})
}

// Keep a removed arrival visible to the local operator in its original profile.
// Other callers must still have authority over a live or archived instance.
func (h *BaseHandlers) authorizeMoveJournal(c *gin.Context, j *instancemove.Journal) bool {
	if j.Role == instancemove.Target && (j.Phase == instancemove.Canceled || j.Phase == instancemove.Superseded ||
		j.Phase == instancemove.Arriving) {
		if !h.instanceMoveOperator(c) {
			return false
		}
		scope, err := h.instanceProfileScope(c)
		if err != nil {
			h.respondProfileReadScopeError(c, err)
			return false
		}
		if scope.AllProfiles || scope.ProfileID == j.Local().ProfileID {
			return true
		}
	} else {
		instance, ok := h.instanceByID(c, j.InstanceID, instanceListVerb)
		if !ok {
			return false
		}
		if instance.ProfileID == j.Local().ProfileID && instance.WorkspaceID == j.Local().WorkspaceID {
			return true
		}
	}
	respondInstanceMoveError(c, instancemove.ErrMissing, nil)
	return false
}
