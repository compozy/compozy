package core

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/api/contract"
	looppkg "github.com/compozy/compozy/internal/loop"
	sessionpkg "github.com/compozy/compozy/internal/session"
	"github.com/gin-gonic/gin"
)

type InstanceGoalReader interface {
	ListInstanceGoals(ctx context.Context, instanceID string, limit, offset int) ([]sessionpkg.GoalSnapshot, error)
}

func (h *BaseHandlers) ListAgentInstanceGoals(c *gin.Context) {
	instance, ok := h.instanceTarget(c, "reports")
	if !ok {
		return
	}
	reader, ok := h.Loops.(InstanceGoalReader)
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("the Goal service is unavailable"))
		return
	}
	limit, err := strconv.Atoi(c.DefaultQuery("limit", "50"))
	if err != nil || limit < 1 || limit > 100 {
		h.respondError(c, http.StatusUnprocessableEntity, errors.New("limit must be from 1 to 100"))
		return
	}
	offset, err := strconv.Atoi(c.DefaultQuery("offset", "0"))
	if err != nil || offset < 0 || offset > math.MaxInt-limit {
		h.respondError(c, http.StatusUnprocessableEntity, errors.New("invalid Goal offset"))
		return
	}
	page, err := InstanceGoalPage(c.Request.Context(), reader, instance.ID, limit, offset)
	if err != nil {
		h.instanceError(c, err)
		return
	}
	c.JSON(http.StatusOK, page)
}

// InstanceGoalPage projects the same bounded page for authorized API and native callers.
func InstanceGoalPage(
	ctx context.Context,
	reader InstanceGoalReader,
	id string,
	limit, offset int,
) (contract.AgentInstanceGoalsResponse, error) {
	rows, err := reader.ListInstanceGoals(ctx, id, limit+1, offset)
	if err != nil {
		return contract.AgentInstanceGoalsResponse{}, err
	}
	page := contract.AgentInstanceGoalsResponse{Goals: make([]contract.GoalSnapshot, 0, min(len(rows), limit))}
	if len(rows) > limit {
		page.NextOffset = new(offset + limit)
		rows = rows[:limit]
	}
	for i := range rows {
		if rows[i].InstanceID != id {
			return contract.AgentInstanceGoalsResponse{}, agentinstance.ErrForbidden
		}
		goal, err := GoalSnapshotPayloadFromSession(&rows[i])
		if err != nil {
			return contract.AgentInstanceGoalsResponse{}, err
		}
		page.Goals = append(page.Goals, *goal)
	}
	return page, nil
}

// GetSessionGoal returns the newest visible session-origin Goal or an explicit null projection.
func (h *BaseHandlers) GetSessionGoal(c *gin.Context) {
	service, ok := h.requireLoopService(c)
	if !ok {
		return
	}
	scope, sessionID, _, ok := h.routeSessionInWorkspace(c)
	if !ok {
		return
	}
	snapshot, err := service.GetSessionGoal(
		c.Request.Context(),
		scope.SessionWorkspaceID(),
		sessionID,
	)
	if err != nil {
		if errors.Is(err, sessionpkg.ErrSessionNotFound) {
			h.respondError(c, http.StatusNotFound, err)
		} else {
			h.respondLoopError(c, err)
		}
		return
	}
	payload, err := goalSnapshotPayload(snapshot)
	if err != nil {
		h.respondLoopError(c, err)
		return
	}
	c.JSON(http.StatusOK, contract.SessionGoalResponse{Goal: payload})
}

// ListGoalTurns returns one validated run-wide Goal audit page.
func (h *BaseHandlers) ListGoalTurns(c *gin.Context) {
	service, ok := h.requireLoopService(c)
	if !ok {
		return
	}
	readScope, ok := h.requireLoopRunProfileWithResponder(c, service, c.Param("run_id"), false, h.respondLoopError)
	if !ok {
		return
	}
	query, err := ParseGoalTurnListQuery(c)
	if err != nil {
		h.respondGoalTurnFilterError(c)
		return
	}
	query.ReadScope = readScope
	page, err := service.ListGoalTurns(
		c.Request.Context(),
		c.Param("workspace_id"),
		c.Param("run_id"),
		query,
	)
	if err != nil {
		h.respondLoopError(c, err)
		return
	}
	payload, err := goalTurnPagePayload(page)
	if err != nil {
		h.respondLoopError(c, err)
		return
	}
	c.JSON(http.StatusOK, payload)
}

// ParseGoalTurnListQuery enforces the public cursor and filter contract without clamping.
func ParseGoalTurnListQuery(c *gin.Context) (GoalTurnListQuery, error) {
	if c == nil {
		return GoalTurnListQuery{}, errors.New("goal turn query context is required")
	}
	query := GoalTurnListQuery{NodeID: strings.TrimSpace(c.Query("node")), Limit: 50}
	if raw, present := c.GetQuery("node"); present && strings.TrimSpace(raw) == "" {
		return GoalTurnListQuery{}, errors.New("node must be nonempty when present")
	}
	if raw, present := c.GetQuery("item"); present {
		item, err := parseNonnegativeGoalQueryInt(raw, "item")
		if err != nil {
			return GoalTurnListQuery{}, err
		}
		if query.NodeID == "" {
			return GoalTurnListQuery{}, errors.New("item requires node")
		}
		query.ItemIndex = &item
	}
	if raw, present := c.GetQuery("after_seq"); present {
		after, err := parseNonnegativeGoalQueryInt64(raw, "after_seq")
		if err != nil {
			return GoalTurnListQuery{}, err
		}
		query.AfterSeq = after
	}
	if raw, present := c.GetQuery("limit"); present {
		limit, err := parseNonnegativeGoalQueryInt(raw, "limit")
		if err != nil || limit < 1 || limit > 200 {
			return GoalTurnListQuery{}, errors.New("limit must be between 1 and 200")
		}
		query.Limit = limit
	}
	return query, nil
}

func parseNonnegativeGoalQueryInt(raw string, name string) (int, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return 0, fmt.Errorf("%s must be nonempty", name)
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < 0 {
		return 0, fmt.Errorf("%s must be a nonnegative integer", name)
	}
	return parsed, nil
}

func parseNonnegativeGoalQueryInt64(raw string, name string) (int64, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return 0, fmt.Errorf("%s must be nonempty", name)
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil || parsed < 0 {
		return 0, fmt.Errorf("%s must be a nonnegative integer", name)
	}
	return parsed, nil
}

func (h *BaseHandlers) respondGoalTurnFilterError(c *gin.Context) {
	reason := contract.GoalReasonTurnFilterInvalid
	c.JSON(http.StatusUnprocessableEntity, contract.GoalCommandResult{
		Outcome: contract.GoalOutcomeError, ReasonCode: &reason,
	})
}

func goalContractValidationError(detail string) error {
	return fmt.Errorf("%w: %s", looppkg.ErrValidation, detail)
}
