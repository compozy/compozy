package core

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/transcript"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/gin-gonic/gin"
)

const (
	traceInvalidInputCode = "invalid_input"
	traceSinceField       = "since"
	traceUntilField       = "until"
)

// SessionTraceReader reads the turns and tool calls of one session without their bodies.
type SessionTraceReader interface {
	SessionTrace(context.Context, transcript.TraceQuery) (transcript.TracePage, error)
}

// SessionTrace returns one page of turns and tool calls without their input and output.
func (h *BaseHandlers) SessionTrace(c *gin.Context) {
	query, err := parseSessionTraceQuery(c)
	if err != nil {
		h.respondSessionTraceError(c, err)
		return
	}
	id, ok := h.routeSessionTrace(c)
	if !ok {
		return
	}
	reader, ok := h.Sessions.(SessionTraceReader)
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("session trace is unavailable"))
		return
	}
	query.SessionID = id
	page, err := reader.SessionTrace(c.Request.Context(), query)
	if err != nil {
		h.logSessionReadError("trace", id, err)
		h.respondSessionTraceError(c, err)
		return
	}
	c.JSON(http.StatusOK, page)
}

func (h *BaseHandlers) respondSessionTraceError(c *gin.Context, err error) {
	if invalid, ok := errors.AsType[*transcript.TraceInputError](err); ok {
		c.JSON(http.StatusBadRequest, contract.ErrorPayload{
			Error: invalid.Message, Code: traceInvalidInputCode, Field: invalid.Field,
		})
		return
	}
	h.respondError(c, StatusForSessionError(err), err)
}

func parseSessionTraceQuery(c *gin.Context) (transcript.TraceQuery, error) {
	query := transcript.TraceQuery{
		Limit:  transcript.DefaultTraceLimit,
		Before: strings.TrimSpace(c.Query("before")),
		After:  strings.TrimSpace(c.Query("after")),
	}
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		limit, err := ParseOptionalInt(raw)
		if err != nil {
			return query, &transcript.TraceInputError{Field: limitKey, Message: "limit must be an integer"}
		}
		query.Limit = limit
	}
	for _, bound := range []struct {
		field  string
		target *time.Time
	}{{traceSinceField, &query.Since}, {traceUntilField, &query.Until}} {
		value, err := ParseOptionalTime(c.Query(bound.field))
		if err != nil {
			return query, &transcript.TraceInputError{
				Field: bound.field, Message: bound.field + " must be an RFC 3339 time",
			}
		}
		*bound.target = value
	}
	return query, query.Validate()
}

// routeSessionTrace admits the session as the other session reads do. Each session that the caller
// cannot read has the same answer, so the route does not tell that the session exists.
func (h *BaseHandlers) routeSessionTrace(c *gin.Context) (string, bool) {
	var scope workspaceScope
	workspaceID := ""
	global := strings.TrimSpace(c.Param("workspace_id")) == ""
	if !global {
		resolved, ok := h.resolveWorkspaceScope(c)
		if !ok {
			return "", false
		}
		scope, workspaceID = resolved, resolved.SessionWorkspaceID()
	}
	info, err := h.requireSessionInWorkspace(c.Request.Context(), workspaceID, c.Param("session_id"))
	if err != nil {
		if status := statusForWorkspaceScopedResourceError(err); status != http.StatusNotFound {
			h.respondError(c, status, err)
			return "", false
		}
		respondSessionNotFound(c)
		return "", false
	}
	profile, err := h.sessionProfileScope(c, info.ProfileID, !global)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return "", false
	}
	if !profile.Matches(info.ProfileID) ||
		(scope.Resolved.Scope == workspacepkg.ScopeUser && !scope.AllUserProfiles &&
			scope.Resolved.ProfileID != info.ProfileID) {
		respondSessionNotFound(c)
		return "", false
	}
	return info.ID, true
}

func respondSessionNotFound(c *gin.Context) {
	c.JSON(http.StatusNotFound, contract.ErrorPayload{Code: sessionNotFoundCode, Error: sessionNotFoundMessage})
}
