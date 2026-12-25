package core

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/cases"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/gin-gonic/gin"
)

func RegisterCaseRoutes(api gin.IRouter, h *BaseHandlers) {
	routes := api.Group("/cases")
	routes.GET("", h.ListCases)
	routes.GET("/stream", h.StreamCases)
	routes.GET("/:id", h.GetCase)
	routes.GET("/:id/attempts", h.GetCaseAttempts)
	routes.GET("/:id/events", h.GetCaseEvents)
	routes.POST("/:id/outcome", h.PostCaseOutcome)
	routes.DELETE("/:id/outcome", h.DeleteCaseOutcome)
}

func (h *BaseHandlers) caseService() *cases.Service {
	provider, ok := h.SessionCatalog.(interface{ CaseLedger() cases.Ledger })
	if !ok {
		return nil
	}
	return cases.NewService(provider.CaseLedger(), cases.WithClock(h.Now))
}

func (h *BaseHandlers) caseAccess(c *gin.Context) (cases.AccessFilter, bool) {
	access, respond := h.resolveCaseAccess(c)
	if respond != nil {
		respond()
		return access, false
	}
	return access, true
}

// resolveCaseAccess writes nothing: the returned function, set only on failure, answers the request.
func (h *BaseHandlers) resolveCaseAccess(c *gin.Context) (cases.AccessFilter, func()) {
	scope, err := h.resolveProfileReadScope(c)
	if err != nil {
		return cases.AccessFilter{}, func() { h.respondProfileReadScopeError(c, err) }
	}
	access := cases.AccessFilter{ProfileID: scope.ProfileID, AllProfiles: scope.AllProfiles, AllWorkspaces: true}
	caller, err := h.resolveProfileReadCaller(c, "")
	if err != nil {
		return access, func() { h.respondError(c, StatusForAgentIdentityError(err), err) }
	}
	if caller.sessionProfileID == "" {
		return access, nil
	}
	narrowed, err := AgentCaseAccess(c.Request.Context(), h.WorkspaceAccess, h.Workspaces, workspaceaccess.ActorRef{
		Kind:        workspaceaccess.ActorAgentSession,
		SessionID:   caller.caller.Session.ID,
		WorkspaceID: caller.caller.Session.WorkspaceID,
		AgentName:   caller.caller.Session.AgentName,
	}, access)
	if err != nil {
		if listErr, ok := errors.AsType[*caseWorkspaceListError](err); ok {
			return narrowed, func() { h.respondError(c, http.StatusServiceUnavailable, listErr.err) }
		}
		return narrowed, func() { h.respondError(c, StatusForAgentIdentityError(err), err) }
	}
	return narrowed, nil
}

func (h *BaseHandlers) ListCases(c *gin.Context) {
	access, ok := h.caseAccess(c)
	if !ok {
		return
	}
	q := cases.Query{
		Search:       c.Query("q"),
		States:       c.QueryArray("state"),
		Sources:      c.QueryArray("source"),
		Agents:       c.QueryArray("agent"),
		WorkspaceIDs: c.QueryArray("workspace_ids"),
		SessionID:    c.Query("session_id"),
		Stage:        c.Query("stage"),
		Cursor:       c.Query("cursor"),
	}
	var err error
	if raw := c.Query("limit"); raw != "" {
		q.Limit, err = strconv.Atoi(raw)
		if err != nil || q.Limit < 1 {
			h.caseError(c, &cases.FilterError{Field: limitKey})
			return
		}
	}
	for _, field := range []struct {
		name   string
		target *time.Time
	}{{sinceQueryKey, &q.Since}, {untilQueryKey, &q.Until}} {
		if raw := c.Query(field.name); raw != "" {
			*field.target, err = time.Parse(time.RFC3339Nano, raw)
			if err != nil {
				h.caseError(c, &cases.FilterError{Field: field.name})
				return
			}
		}
	}
	for _, ref := range c.QueryArray("workspace") {
		workspace, err := h.Workspaces.Resolve(c.Request.Context(), ref)
		if err != nil {
			h.respondError(c, StatusForWorkspaceError(err), err)
			return
		}
		q.WorkspaceIDs = append(q.WorkspaceIDs, workspace.ID)
	}
	page, err := h.caseService().List(c.Request.Context(), q, access)
	if err != nil {
		h.caseError(c, err)
		return
	}
	c.JSON(http.StatusOK, page)
}

func (h *BaseHandlers) GetCase(c *gin.Context) {
	access, ok := h.caseAccess(c)
	if !ok {
		return
	}
	value, err := h.caseService().Get(c.Request.Context(), c.Param("id"), access, c.Query(attemptIDQueryKey))
	if err != nil {
		h.caseError(c, err)
		return
	}
	c.JSON(http.StatusOK, value)
}

func (h *BaseHandlers) caseError(c *gin.Context, err error) {
	status, code := http.StatusInternalServerError, "cases_unavailable"
	switch {
	case errors.Is(err, cases.ErrNotFound):
		status, code = http.StatusNotFound, "case_not_found"
	case errors.Is(err, cases.ErrCursorInvalid):
		status, code = http.StatusUnprocessableEntity, "case_cursor_invalid"
	case errors.Is(err, cases.ErrFilterInvalid):
		status, code = http.StatusUnprocessableEntity, "case_filter_invalid"
	case errors.Is(err, cases.ErrUnavailable):
		status = http.StatusServiceUnavailable
	default:
		if refused, refusedCode := caseOutcomeStatus(err); refused != 0 {
			status, code = refused, refusedCode
		}
	}
	payload := contract.ErrorPayload{Code: code, Error: cases.ErrorText(code)}
	if field, ok := errors.AsType[*cases.FilterError](err); ok {
		payload.Field = field.Field
	}
	if invalid, ok := errors.AsType[*cases.OutcomeInvalidError](err); ok {
		payload.Field = invalid.Field
	}
	c.JSON(FailureStatus(c, status, err), payload)
}
