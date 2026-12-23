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
	routes.GET("/:id", h.GetCase)
}

func (h *BaseHandlers) caseService() *cases.Service {
	provider, ok := h.SessionCatalog.(interface{ CaseLedger() cases.Ledger })
	if !ok {
		return nil
	}
	return cases.NewService(provider.CaseLedger(), cases.WithClock(h.Now))
}

func (h *BaseHandlers) caseAccess(c *gin.Context) (cases.AccessFilter, bool) {
	scope, err := h.resolveProfileReadScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return cases.AccessFilter{}, false
	}
	access := cases.AccessFilter{ProfileID: scope.ProfileID, AllProfiles: scope.AllProfiles, AllWorkspaces: true}
	caller, err := h.resolveProfileReadCaller(c, "")
	if err != nil {
		h.respondError(c, StatusForAgentIdentityError(err), err)
		return access, false
	}
	if caller.sessionProfileID == "" {
		return access, true
	}
	access.AllWorkspaces = false
	access.WorkspaceIDs = []string{caller.caller.Session.WorkspaceID}
	if h.WorkspaceAccess != nil {
		decision, policyErr := h.WorkspaceAccess.Authorize(c.Request.Context(), workspaceaccess.Request{
			Actor: workspaceaccess.ActorRef{
				Kind:        workspaceaccess.ActorAgentSession,
				SessionID:   caller.caller.Session.ID,
				WorkspaceID: caller.caller.Session.WorkspaceID,
				AgentName:   caller.caller.Session.AgentName,
			},
			Target: workspaceaccess.TargetRef{
				Kind:        workspaceaccess.TargetAggregate,
				Surface:     "cases",
				ProfileID:   scope.ProfileID,
				AllProfiles: scope.AllProfiles,
			},
			ReadOnly: true,
			Seam:     workspaceaccess.SeamCatalog,
		})
		if policyErr != nil {
			h.respondError(c, StatusForAgentIdentityError(policyErr), policyErr)
			return access, false
		}
		access.AllWorkspaces = decision.Allowed
		if !access.AllWorkspaces && h.Workspaces != nil {
			workspaces, listErr := h.Workspaces.List(c.Request.Context())
			if listErr != nil {
				h.respondError(c, http.StatusServiceUnavailable, listErr)
				return access, false
			}
			for _, workspace := range workspaces {
				if workspace.ID == caller.caller.Session.WorkspaceID {
					continue
				}
				decision, policyErr := h.WorkspaceAccess.Authorize(c.Request.Context(), workspaceaccess.Request{
					Actor: workspaceaccess.ActorRef{
						Kind:        workspaceaccess.ActorAgentSession,
						SessionID:   caller.caller.Session.ID,
						WorkspaceID: caller.caller.Session.WorkspaceID,
						AgentName:   caller.caller.Session.AgentName,
					},
					Target: workspaceaccess.TargetRef{
						Kind:        workspaceaccess.TargetWorkspace,
						WorkspaceID: workspace.ID,
						ProfileID:   scope.ProfileID,
						Surface:     "cases",
					},
					ReadOnly: true,
					Seam:     workspaceaccess.SeamCatalog,
				})
				if policyErr != nil {
					h.respondError(c, StatusForAgentIdentityError(policyErr), policyErr)
					return access, false
				}
				if decision.Allowed {
					access.WorkspaceIDs = append(access.WorkspaceIDs, workspace.ID)
				}
			}
		}
	}
	return access, true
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
			h.caseError(c, &cases.FilterError{Field: "limit"})
			return
		}
	}
	for _, field := range []struct {
		name   string
		target *time.Time
	}{{"since", &q.Since}, {"until", &q.Until}} {
		if raw := c.Query(field.name); raw != "" {
			*field.target, err = time.Parse(time.RFC3339Nano, raw)
			if err != nil {
				h.caseError(c, &cases.FilterError{Field: field.name})
				return
			}
		}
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
	value, err := h.caseService().Get(c.Request.Context(), c.Param("id"), access, c.Query("attempt_id"))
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
	}
	payload := contract.ErrorPayload{Code: code, Error: code}
	if field, ok := errors.AsType[*cases.FilterError](err); ok {
		payload.Field = field.Field
	}
	c.JSON(status, payload)
}
