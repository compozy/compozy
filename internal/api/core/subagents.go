package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/listcursor"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/gin-gonic/gin"
)

func (h *BaseHandlers) ListSessionSubagents(c *gin.Context) {
	if !h.requireSubagents(c) {
		return
	}
	id := c.Param("session_id")
	workspaceID, ok := h.subagentWorkspace(c, "session_not_found", "Session "+id+" not found.")
	if !ok {
		return
	}
	parent := h.authorizeSubagentParent(c, workspaceID, id, false, "session_not_found", "Session "+id+" not found.")
	if parent == nil {
		return
	}
	query, err := parseSubagentListQuery(c)
	if err != nil {
		subagentError(c, 400, cmdPaletteInvalidRequestError, err.Error())
		return
	}
	if query.Archive == "" {
		query.Archive = store.SessionArchiveExclude
		if parent.ArchivedAt != nil {
			query.Archive = store.SessionArchiveInclude
		}
	}
	query.WorkspaceID, query.ParentSessionID = workspaceID, id
	page, err := h.Subagents.List(c.Request.Context(), query)
	if err != nil {
		h.respondSubagentError(c, err)
		return
	}
	payload := contract.SubagentListPayload{Subagents: subagentPagePayloads(page)}
	if page.NextCursor != "" {
		payload.NextCursor = new(page.NextCursor)
	}
	c.JSON(http.StatusOK, payload)
}

func (h *BaseHandlers) GetSubagent(c *gin.Context) {
	row, ok := h.authorizedSubagent(c, false)
	if !ok {
		return
	}
	c.JSON(http.StatusOK, contract.SubagentFromDomain(&row))
}

func (h *BaseHandlers) CancelSubagent(c *gin.Context) {
	row, ok := h.authorizedSubagent(c, true)
	if !ok {
		return
	}
	var request contract.SubagentCancelRequest
	if err := c.ShouldBindJSON(&request); err != nil && !errors.Is(err, io.EOF) {
		subagentError(c, 400, cmdPaletteInvalidRequestError, "Invalid cancellation request.")
		return
	}
	if row.Origin == store.SubagentOriginProviderNative {
		h.respondSubagentError(c, session.ErrSubagentNotCancelable)
		return
	}
	actor := session.SubagentActor{Kind: session.SubagentActorOperator}
	credentials := agentCallerCredentialsFromRequest(c)
	if hasAgentCallerIdentityCredentials(credentials) {
		caller, err := h.resolveAgentCallerForWorkspace(
			c.Request.Context(),
			credentials,
			"subagent.cancel",
			row.WorkspaceID,
		)
		if err != nil {
			h.respondError(c, StatusForAgentIdentityError(err), err)
			return
		}
		actor = session.SubagentActor{
			Kind: session.SubagentActorAgent,
			ID:   caller.Session.ID,
			Caller: &session.SubagentCaller{
				WorkspaceID: caller.Session.WorkspaceID,
				SessionID:   caller.Session.ID,
				AgentName:   caller.Session.AgentName,
			},
		}
	}
	outcome, err := h.Subagents.Cancel(c.Request.Context(), actor, row.ID, request.Reason)
	if err != nil {
		h.respondSubagentError(c, err)
		return
	}
	c.JSON(http.StatusAccepted, contract.SubagentCancelPayload{SubagentID: outcome.ID, Status: outcome.Status})
}

// DeleteSubagent permanently removes a delegated subagent and its child session.
// The service refuses provider-native rows, which follow the parent turn.
func (h *BaseHandlers) DeleteSubagent(c *gin.Context) {
	row, ok := h.authorizedSubagent(c, true)
	if !ok {
		return
	}
	actor, ok := h.subagentMutationActor(c, row.WorkspaceID, "subagent.delete")
	if !ok {
		return
	}
	withChildren, err := parseBoolQuery(c, withChildrenQuery)
	if err != nil {
		h.respondError(c, http.StatusBadRequest, err)
		return
	}
	policy := contract.SessionProcessPolicy(c.Query("processes"))
	if (withChildren || policy != "") && !h.prepareProcessPolicy(c, policy) {
		return
	}
	opts := session.SubagentDeleteOptions{WithChildren: withChildren}
	if policy == contract.SessionProcessesTerminate {
		opts.BeforeDelete = func(ctx context.Context, info *session.Info) error {
			if failure := h.settleProcessPolicy(ctx, info, policy); failure != nil {
				return failure
			}
			return nil
		}
		opts.ContinueCleanup = func(id string, err error) { h.continueProcessCleanup(id, policy, err) }
	}
	if err := h.Subagents.Delete(c.Request.Context(), actor, row.WorkspaceID, row.ID, opts); err != nil {
		if failure, ok := errors.AsType[*processPolicyFailure](err); ok {
			h.respondError(c, failure.status, failure.err)
			return
		}
		h.respondSubagentError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *BaseHandlers) requireSubagents(c *gin.Context) bool {
	if h.Subagents == nil {
		subagentError(c, http.StatusServiceUnavailable, "feature_unavailable", "Subagents are unavailable.")
		return false
	}
	return true
}

func (h *BaseHandlers) authorizedSubagent(c *gin.Context, write bool) (session.Subagent, bool) {
	if !h.requireSubagents(c) {
		return session.Subagent{}, false
	}
	id := c.Param("subagent_id")
	message := "Subagent " + id + " not found."
	workspaceID, ok := h.subagentWorkspace(c, "subagent_not_found", message)
	if !ok {
		return session.Subagent{}, false
	}
	row, err := h.Subagents.Get(c.Request.Context(), workspaceID, id)
	if err != nil {
		if errors.Is(err, session.ErrSubagentNotFound) || errors.Is(err, store.ErrSubagentNotFound) {
			subagentError(c, 404, "subagent_not_found", message)
		} else {
			h.respondSubagentError(c, err)
		}
		return session.Subagent{}, false
	}
	if row.WorkspaceID != workspaceID ||
		h.authorizeSubagentParent(c, workspaceID, row.ParentSessionID, write, "subagent_not_found", message) == nil {
		if row.WorkspaceID != workspaceID {
			subagentError(c, 404, "subagent_not_found", message)
		}
		return session.Subagent{}, false
	}
	return row, true
}

func (h *BaseHandlers) subagentWorkspace(c *gin.Context, code, message string) (string, bool) {
	if h.Workspaces == nil {
		subagentError(c, 503, "feature_unavailable", "Workspace resolver is unavailable.")
		return "", false
	}
	resolved, err := h.Workspaces.Resolve(c.Request.Context(), workspaceRefFromRoute(c))
	if err != nil {
		subagentError(c, 404, code, message)
		return "", false
	}
	return resolved.ID, true
}

func (h *BaseHandlers) authorizeSubagentParent(
	c *gin.Context,
	workspaceID, parentID string,
	write bool,
	code, message string,
) *session.Info {
	info, err := h.requireSessionInWorkspace(c.Request.Context(), workspaceID, parentID)
	if err != nil {
		subagentError(c, 404, code, message)
		return nil
	}
	var selection resolvedProfileReadScope
	if write {
		selection, err = h.resolveProfileMutationSelectionForWorkspace(c, workspaceID)
	} else {
		selection, err = h.resolveProfileReadSelectionForWorkspace(c, workspaceID)
	}
	if err != nil || !selection.Scope.Matches(info.ProfileID) {
		subagentError(c, 404, code, message)
		return nil
	}
	return info
}

func parseSubagentListQuery(c *gin.Context) (store.SubagentListQuery, error) {
	query := store.SubagentListQuery{Limit: 50, Cursor: c.Query("cursor")}
	query.Archive = store.SessionArchiveFilter(c.Query("archived"))
	if err := query.Archive.Validate(); err != nil {
		return query, errors.New("archived must be exclude, include, or only")
	}
	if raw := c.Query("limit"); c.Request.URL.Query().Has("limit") {
		limit, err := ParseOptionalInt(raw)
		if err != nil || limit < 1 || limit > 200 {
			return query, &session.SubagentError{
				Code:    cmdPaletteInvalidRequestError,
				Message: "limit must be between 1 and 200.",
			}
		}
		query.Limit = limit
	}
	if origin := c.Query("origin"); origin != "" {
		if origin != store.SubagentOriginDelegated && origin != store.SubagentOriginProviderNative {
			return query, &session.SubagentError{
				Code:    cmdPaletteInvalidRequestError,
				Message: "origin must be delegated or provider_native.",
			}
		}
		query.Origins = []string{origin}
	}
	switch order := c.Query("order"); order {
	case "", store.SubagentOrderNewest:
	case store.SubagentOrderUrgency:
		query.Order = order
	default:
		return query, &session.SubagentError{
			Code:    cmdPaletteInvalidRequestError,
			Message: "order must be newest or urgency.",
		}
	}
	if status := c.Query("status"); status != "" {
		for value := range strings.SplitSeq(status, ",") {
			value = strings.TrimSpace(value)
			switch value {
			case store.SubagentStatusQueued, store.SubagentStatusRunning, store.SubagentStatusWaiting,
				store.SubagentStatusCompleted, store.SubagentStatusFailed, store.SubagentStatusCanceled,
				store.SubagentStatusInterrupted:
				query.Statuses = append(query.Statuses, value)
			default:
				return query, &session.SubagentError{
					Code:    cmdPaletteInvalidRequestError,
					Message: fmt.Sprintf("invalid subagent status %q.", value),
				}
			}
		}
		slices.Sort(query.Statuses)
		query.Statuses = slices.Compact(query.Statuses)
	}
	return query, nil
}

func subagentPagePayloads(page store.SubagentPage) []contract.SubagentPayload {
	payloads := make([]contract.SubagentPayload, 0, len(page.Items))
	for i := range page.Items {
		row := &page.Items[i]
		payloads = append(payloads, contract.SubagentFromDomain(&session.Subagent{
			SessionSubagent: *row, SubagentChildFields: page.ChildFields[row.ID],
		}))
	}
	return payloads
}

func subagentError(c *gin.Context, status int, code, message string) {
	c.JSON(status, contract.ErrorPayload{Code: code, Error: message})
}

func (h *BaseHandlers) respondSubagentError(c *gin.Context, err error) {
	if isolation, ok := errors.AsType[*session.ErrSubagentIsolationFailed](err); ok {
		subagentError(c, http.StatusUnprocessableEntity, "isolation_failed", isolation.Error())
		return
	}

	switch {
	case errors.Is(err, session.ErrSubagentNotFound), errors.Is(err, store.ErrSubagentNotFound):
		subagentError(c, 404, "subagent_not_found", "Subagent "+c.Param("subagent_id")+" not found.")
	case errors.Is(err, session.ErrSubagentNotCancelable):
		subagentError(
			c,
			409,
			"subagent_not_cancelable",
			"Provider-native subagents cannot be canceled; stop the parent turn instead.",
		)
	case errors.Is(err, session.ErrSubagentNotDeletable):
		subagentError(
			c,
			409,
			"subagent_not_deletable",
			"Provider-native subagents cannot be deleted; stop the parent turn instead.",
		)
	case isSubagentActionConflict(err),
		errors.Is(err, session.ErrSessionArchiveStopFailed),
		errors.Is(err, session.ErrSessionArchiveRequiresStopped):
		h.respondError(c, StatusForSessionError(err), err)
	case errors.Is(err, session.ErrValidation):
		subagentError(c, http.StatusBadRequest, cmdPaletteInvalidRequestError, err.Error())
	case errors.Is(err, session.ErrSubagentParentNotActive):
		subagentError(
			c,
			http.StatusConflict,
			"parent_not_active",
			"Subagents require an active turn in the calling session.",
		)
	case errors.Is(err, session.ErrSubagentCapabilityDenied):
		subagentError(c, http.StatusForbidden, "capability_denied", err.Error())
	case errors.Is(err, session.ErrSubagentInvalidRequest), errors.Is(err, listcursor.ErrInvalid):
		subagentError(c, 400, cmdPaletteInvalidRequestError, err.Error())
	default:
		h.respondError(c, 500, err)
	}
}
