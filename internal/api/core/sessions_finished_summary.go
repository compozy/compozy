package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/store"
	"github.com/gin-gonic/gin"
)

// FinishedSessionSummaryQuery scopes a daily finished-session summary query.
type FinishedSessionSummaryQuery struct {
	ReadScope     store.ReadScope
	WorkspaceID   string
	AllWorkspaces bool
	WorkspaceIDs  []string
	EndedSince    time.Time
}

// FinishedSessionSummarizer returns per-day finished normal session counts.
type FinishedSessionSummarizer interface {
	SummarizeFinishedSessions(
		ctx context.Context,
		query FinishedSessionSummaryQuery,
	) (contract.FinishedSessionsSummaryResponse, error)
}

// SummarizeFinishedSessions aggregates finished normal sessions per daemon-local day.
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
	if group := strings.TrimSpace(c.Query("group_by")); group != "" && group != "day" {
		h.respondError(c, http.StatusBadRequest, errors.New("api: group_by must be day"))
		return
	}
	endedSince, err := parseRequiredFinishedSince(c.Query("ended_since"))
	if err != nil {
		h.respondError(c, http.StatusBadRequest, err)
		return
	}
	all, err := ParseOptionalBool(c.Query("all_workspaces"))
	ids := c.QueryArray("workspace_id")
	if err != nil || len(c.Request.URL.Query()["all_workspaces"]) > 1 || (!all && len(ids) == 0) ||
		c.Request.URL.Query().Has("workspace_ids") {
		h.respondError(c, http.StatusBadRequest, errors.New("api: choose workspace_id or all_workspaces=true"))
		return
	}
	ids, err = parseBreadthWorkspaceIDs(c, ids, true, h.Workspaces)
	if err == nil && all {
		ids, err = defaultActiveWorkspaceIDs(c.Request.Context(), h.Workspaces, ids)
	}
	if err != nil {
		h.respondError(c, http.StatusBadRequest, err)
		return
	}
	query := FinishedSessionSummaryQuery{
		ReadScope:     resolved.Scope,
		AllWorkspaces: all || len(ids) > 1,
		WorkspaceIDs:  ids,
		EndedSince:    endedSince,
	}
	if !all && len(ids) == 1 {
		query.AllWorkspaces = false
		query.WorkspaceID = ids[0]
		query.WorkspaceIDs = nil
	}
	response, err := h.FinishedSessions.SummarizeFinishedSessions(c.Request.Context(), query)
	if err != nil {
		h.respondError(c, StatusForActorError(err), err)
		return
	}
	c.JSON(http.StatusOK, response)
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
