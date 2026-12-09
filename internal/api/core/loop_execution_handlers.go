package core

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/gin-gonic/gin"
)

// ListLoopExecutions returns one scoped page of Loop execution records.
func (h *BaseHandlers) ListLoopExecutions(c *gin.Context) {
	reader, ok := h.requireLoopExecutionReader(c)
	if !ok {
		return
	}
	scope, ok := h.loopExecutionScope(c)
	if !ok {
		return
	}
	limit, err := ParseOptionalInt(c.Query("limit"))
	if err != nil {
		h.respondLoopExecutionError(c, fmt.Errorf("%w: limit: %v", execution.ErrValidation, err))
		return
	}
	endedSince, err := executionEndedSince(c)
	if err != nil {
		h.respondLoopExecutionError(c, err)
		return
	}
	runID := strings.TrimSpace(c.Param("run_id"))
	if runID == "" {
		runID = strings.TrimSpace(c.Query("run_id"))
	}
	query := execution.Query{
		Scope:      scope,
		RunID:      runID,
		NodeID:     c.Query("node_id"),
		Status:     execution.Status(c.Query("status")),
		EndedSince: endedSince,
		Cursor:     c.Query("cursor"),
		Limit:      limit,
	}
	for _, kind := range c.QueryArray("kind") {
		query.Kinds = append(query.Kinds, execution.Kind(kind))
	}
	response, err := reader.ListLoopExecutions(c.Request.Context(), query)
	if err != nil {
		h.respondLoopExecutionError(c, err)
		return
	}
	c.JSON(http.StatusOK, response)
}

// GetLoopExecution returns one Loop execution record with metadata.
func (h *BaseHandlers) GetLoopExecution(c *gin.Context) {
	reader, key, ok := h.loopExecutionKey(c)
	if !ok {
		return
	}
	response, err := reader.GetLoopExecution(c.Request.Context(), key)
	if err != nil {
		h.respondLoopExecutionError(c, err)
		return
	}
	c.JSON(http.StatusOK, response)
}

// ReadLoopExecutionResult returns one bounded base64-paged byte slice of a Loop execution result.
func (h *BaseHandlers) ReadLoopExecutionResult(c *gin.Context) {
	reader, key, ok := h.loopExecutionKey(c)
	if !ok {
		return
	}
	offset, offsetErr := ParseOptionalInt64(c.Query("offset"))
	limit, limitErr := ParseOptionalInt64(c.Query("limit"))
	if offsetErr != nil || limitErr != nil {
		h.respondLoopExecutionError(c, execution.ErrInvalidRange)
		return
	}
	response, err := reader.ReadLoopExecutionResult(c.Request.Context(), key, offset, limit)
	if err != nil {
		h.respondLoopExecutionError(c, err)
		return
	}
	c.JSON(http.StatusOK, response)
}

// SummarizeLoopExecutions aggregates terminal Loop executions per requested-offset or daemon-local day.
func (h *BaseHandlers) SummarizeLoopExecutions(c *gin.Context) {
	reader, ok := h.requireLoopExecutionReader(c)
	if !ok {
		return
	}
	scope, ok := h.loopExecutionScope(c)
	if !ok {
		return
	}
	if group := c.Query("group_by"); group != "" && group != "day" {
		h.respondLoopExecutionError(c, fmt.Errorf("%w: group_by must be day", execution.ErrValidation))
		return
	}
	endedSince, err := executionEndedSince(c)
	if err != nil {
		h.respondLoopExecutionError(c, err)
		return
	}
	tzOffsetMinutes, err := parseOptionalTZOffsetMinutes(c)
	if err != nil {
		h.respondLoopExecutionError(c, fmt.Errorf("%w: %v", execution.ErrValidation, err))
		return
	}
	response, err := reader.SummarizeLoopExecutions(
		c.Request.Context(),
		execution.SummaryQuery{Scope: scope, EndedSince: endedSince, TZOffsetMinutes: tzOffsetMinutes},
	)
	if err != nil {
		h.respondLoopExecutionError(c, err)
		return
	}
	c.JSON(http.StatusOK, response)
}

func (h *BaseHandlers) requireLoopExecutionReader(c *gin.Context) (execution.Reader, bool) {
	service, ok := h.requireLoopService(c)
	if !ok {
		return nil, false
	}
	reader, ok := service.(execution.Reader)
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("loop execution reader is unavailable"))
	}
	return reader, ok
}

func (h *BaseHandlers) loopExecutionKey(c *gin.Context) (execution.Reader, execution.Key, bool) {
	reader, ok := h.requireLoopExecutionReader(c)
	if !ok {
		return nil, execution.Key{}, false
	}
	scope, ok := h.loopExecutionScope(c)
	if !ok {
		return nil, execution.Key{}, false
	}
	return reader, execution.Key{
		ReadScope:   scope.ReadScope,
		WorkspaceID: scope.WorkspaceID,
		RunID:       c.Param("run_id"),
		ExecutionID: c.Param("execution_id"),
	}, true
}

func executionEndedSince(c *gin.Context) (time.Time, error) {
	value := strings.TrimSpace(c.Query("ended_since"))
	if value == "" {
		return time.Time{}, nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: ended_since must be an RFC3339 timestamp", execution.ErrValidation)
	}
	return parsed.UTC(), nil
}

func (h *BaseHandlers) respondLoopExecutionError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, execution.ErrNotFound):
		c.JSON(
			http.StatusNotFound,
			contract.LoopExecutionError{Code: "loop_execution_not_found", Message: "Loop execution not found."},
		)
	case errors.Is(err, execution.ErrResultNotFound):
		c.JSON(
			http.StatusNotFound,
			contract.LoopExecutionError{
				Code:    "loop_execution_result_not_found",
				Message: "Loop execution result not found.",
			},
		)
	case errors.Is(err, execution.ErrValidation), errors.Is(err, execution.ErrInvalidRange):
		c.JSON(http.StatusBadRequest, contract.ErrorPayload{Code: "invalid_loop_execution_query", Error: err.Error()})
	default:
		h.respondLoopError(c, err)
	}
}
