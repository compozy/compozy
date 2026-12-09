package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/store"
	"github.com/gin-gonic/gin"
)

const (
	minSummaryTZOffsetMinutes = -840
	maxSummaryTZOffsetMinutes = 840
)

// FinishedSessionSummaryQuery scopes a daily finished-session summary query.
type FinishedSessionSummaryQuery struct {
	ReadScope       store.ReadScope
	WorkspaceID     string
	AllWorkspaces   bool
	WorkspaceIDs    []string
	EndedSince      time.Time
	TZOffsetMinutes *int
}

// FinishedSessionSummarizer returns per-day finished normal session counts.
type FinishedSessionSummarizer interface {
	SummarizeFinishedSessions(
		ctx context.Context,
		query FinishedSessionSummaryQuery,
	) (contract.FinishedSessionsSummaryResponse, error)
}

// SummarizeFinishedSessions aggregates finished normal sessions per requested-offset or daemon-local day.
func (h *BaseHandlers) SummarizeFinishedSessions(c *gin.Context) {
	if h.FinishedSessions == nil {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("api: finished session summary is unavailable"))
		return
	}
	if !h.requireOperatorOrGrantedAgent(c, "aggregate finished sessions") {
		return
	}
	resolved, err := h.resolveProfileReadSelectionForWorkspace(c, "")
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	query, err := h.parseFinishedSessionSummaryQuery(c, resolved.Scope)
	if err != nil {
		h.respondError(c, http.StatusBadRequest, err)
		return
	}
	response, err := h.FinishedSessions.SummarizeFinishedSessions(c.Request.Context(), query)
	if err != nil {
		h.respondError(c, StatusForActorError(err), err)
		return
	}
	c.JSON(http.StatusOK, response)
}

func (h *BaseHandlers) parseFinishedSessionSummaryQuery(
	c *gin.Context,
	scope store.ReadScope,
) (FinishedSessionSummaryQuery, error) {
	if group := strings.TrimSpace(c.Query("group_by")); group != "" && group != "day" {
		return FinishedSessionSummaryQuery{}, errors.New("api: group_by must be day")
	}
	endedSince, err := parseRequiredFinishedSince(c.Query("ended_since"))
	if err != nil {
		return FinishedSessionSummaryQuery{}, err
	}
	tzOffsetMinutes, err := parseOptionalTZOffsetMinutes(c)
	if err != nil {
		return FinishedSessionSummaryQuery{}, err
	}
	all, err := ParseOptionalBool(c.Query("all_workspaces"))
	ids := c.QueryArray("workspace_id")
	if err != nil || len(c.Request.URL.Query()["all_workspaces"]) > 1 || (!all && len(ids) == 0) ||
		c.Request.URL.Query().Has("workspace_ids") {
		return FinishedSessionSummaryQuery{}, errors.New("api: choose workspace_id or all_workspaces=true")
	}
	ids, err = parseBreadthWorkspaceIDs(c, ids, true, h.Workspaces)
	if err == nil && all {
		ids, err = defaultActiveWorkspaceIDs(c.Request.Context(), h.Workspaces, ids)
	}
	if err != nil {
		return FinishedSessionSummaryQuery{}, err
	}
	query := FinishedSessionSummaryQuery{
		ReadScope:       scope,
		AllWorkspaces:   all || len(ids) > 1,
		WorkspaceIDs:    ids,
		EndedSince:      endedSince,
		TZOffsetMinutes: tzOffsetMinutes,
	}
	if !all && len(ids) == 1 {
		query.AllWorkspaces = false
		query.WorkspaceID = ids[0]
		query.WorkspaceIDs = nil
	}
	return query, nil
}

func parseOptionalTZOffsetMinutes(c *gin.Context) (*int, error) {
	if c == nil || c.Request == nil || c.Request.URL == nil {
		return nil, nil
	}
	values := c.Request.URL.Query()["tz_offset_minutes"]
	if len(values) == 0 {
		return nil, nil
	}
	if len(values) > 1 {
		return nil, errors.New("api: tz_offset_minutes must be specified at most once")
	}
	raw := strings.TrimSpace(values[0])
	if raw == "" {
		return nil, nil
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil {
		return nil, fmt.Errorf("api: tz_offset_minutes must be an integer: %w", err)
	}
	if parsed < minSummaryTZOffsetMinutes || parsed > maxSummaryTZOffsetMinutes {
		return nil, fmt.Errorf(
			"api: tz_offset_minutes must be between %d and %d",
			minSummaryTZOffsetMinutes,
			maxSummaryTZOffsetMinutes,
		)
	}
	return new(parsed), nil
}

func parseRequiredFinishedSince(raw string) (time.Time, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Time{}, errors.New("api: ended_since is required")
	}
	parsed, err := time.Parse(time.RFC3339Nano, trimmed)
	if err != nil {
		return time.Time{}, fmt.Errorf("api: ended_since must be an RFC3339 timestamp: %w", err)
	}
	return parsed.UTC(), nil
}
