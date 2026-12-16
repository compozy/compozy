package core

import (
	"errors"
	"net/http"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/listcursor"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/gin-gonic/gin"
)

// A direct route must preserve the same grant boundary as native dispatch.
// The caller identity, never the requested root, provides the policy scope.
func (h *BaseHandlers) requireLabelGrant(c *gin.Context, id toolspkg.ToolID) bool {
	if !hasAgentCallerIdentityCredentials(agentCallerCredentialsFromRequest(c)) {
		return true
	}
	caller, ok := h.requireAgentCaller(c, id.String())
	if !ok {
		return false
	}
	if id == toolspkg.ToolIDSessionLabelManage &&
		caller.Session.EffectiveWorkspaceAccess != workspaceaccess.Unrestricted {
		respondLabelError(c, store.LabelFailure("forbidden", nil))
		return false
	}
	if h.Tools == nil {
		respondLabelError(c, store.LabelFailure("unavailable", nil))
		return false
	}
	scope := toolspkg.Scope{
		SessionID:   caller.Session.ID,
		WorkspaceID: caller.Session.WorkspaceID,
		AgentName:   caller.Session.AgentName,
		ProfileID:   caller.Session.ProfileID,
	}
	view, err := h.Tools.Get(c.Request.Context(), scope, id)
	if err != nil || !view.Decision.Callable || view.Decision.ApprovalRequired {
		respondLabelError(c, store.LabelFailure("forbidden", nil))
		return false
	}
	return true
}

func (h *BaseHandlers) requireLabelListGrant(c *gin.Context) bool {
	return h.requireLabelGrant(c, toolspkg.ToolIDSessionList)
}

func RegisterSessionLabelRoutes(api gin.IRouter, h *BaseHandlers) {
	api.GET("/session-labels", h.sessionLabelDefinitions)
	api.POST("/session-labels/edits", h.sessionLabelDefinitions)
	const path = "/workspaces/:workspace_id/sessions/:session_id/labels"
	api.GET(path, h.sessionRootLabels)
	api.PATCH(path, h.sessionRootLabels)
}
func respondLabelError(c *gin.Context, err error) {
	if errors.Is(err, listcursor.ErrInvalid) {
		c.JSON(400, contract.ErrorPayload{Error: listcursor.ErrInvalid.Error()})
		return
	}
	e, ok := errors.AsType[*store.LabelError](err)
	if !ok {
		e = store.LabelFailure("unavailable", nil)
	}
	status := http.StatusConflict
	switch e.Code {
	case "session_label_invalid":
		status = 400
	case "session_label_not_found":
		status = 404
	case "session_label_forbidden":
		status = 403
	case "session_labels_unavailable":
		status = 503
	}
	c.JSON(
		status,
		contract.ErrorPayload{Code: e.Code, Error: e.Message, Details: e.Details, CurrentRevision: e.CurrentRevision},
	)
}
func labelResponse(c *gin.Context, v any, err error) {
	if err != nil {
		respondLabelError(c, err)
		return
	}
	c.JSON(http.StatusOK, v)
}
func (h *BaseHandlers) sessionLabelDefinitions(c *gin.Context) {
	write := c.Request.Method == http.MethodPost
	tool := toolspkg.ToolIDSessionLabelCatalog
	if write {
		tool = toolspkg.ToolIDSessionLabelManage
	}
	if !h.requireLabelGrant(c, tool) {
		return
	}
	selection, err := h.resolveProfileMutationSelectionForWorkspace(c, "")
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	manager, ok := h.Sessions.(store.SessionLabelStore)
	if !ok {
		respondLabelError(c, nil)
		return
	}
	p := selection.Scope.ProfileID
	if write {
		var e store.SessionLabelEdit
		if err := decodeStrictJSONBody(c, &e); err != nil {
			respondLabelError(c, store.InvalidLabel("op", "invalid edit body"))
			return
		}
		v, err := manager.EditLabelCatalog(c.Request.Context(), p, e)
		labelResponse(c, v, err)
		return
	}
	archived, err := parseBoolQuery(c, "archived")
	if err != nil {
		respondLabelError(c, store.InvalidLabel("archived", "expected boolean"))
		return
	}
	limit, err := ParseOptionalInt(c.Query("limit"))
	if err != nil || limit == 0 && c.Request.URL.Query().Has("limit") {
		respondLabelError(c, store.InvalidLabel("limit", "expected 1-100"))
		return
	}
	v, err := manager.ReadLabelCatalog(c.Request.Context(), p, archived, limit, c.Query("cursor"))
	labelResponse(c, v, err)
}
func (h *BaseHandlers) sessionRootLabels(c *gin.Context) {
	tool := toolspkg.ToolIDSessionLabelsGet
	if c.Request.Method == http.MethodPatch {
		tool = toolspkg.ToolIDSessionLabelsUpdate
	}
	if !h.requireLabelGrant(c, tool) {
		return
	}
	manager, ok := h.Sessions.(store.SessionLabelStore)
	if !ok {
		respondLabelError(c, nil)
		return
	}
	workspace, ok := h.resolveWorkspaceScope(c)
	if !ok {
		return
	}
	target := workspace.SessionWorkspaceID()
	if target == "" {
		target = "@user"
	}
	sel, err := h.resolveProfileMutationSelectionForWorkspace(c, target)
	if err != nil {
		if hasAgentCallerIdentityCredentials(agentCallerCredentialsFromRequest(c)) {
			respondLabelError(c, store.LabelFailure("not_found", nil))
		} else {
			h.respondProfileReadScopeError(c, err)
		}
		return
	}
	owner := store.LabelOwner{
		ProfileID:   sel.Scope.ProfileID,
		WorkspaceID: workspace.SessionWorkspaceID(),
		SessionID:   c.Param("session_id"),
	}
	if c.Request.Method == http.MethodGet {
		v, err := manager.RootLabels(c.Request.Context(), owner)
		labelResponse(c, v, err)
		return
	}
	var change store.RootLabelChange
	if err := decodeStrictJSONBody(c, &change); err != nil {
		respondLabelError(c, store.InvalidLabel("change", "invalid assignment body"))
		return
	}
	v, err := manager.ChangeRootLabels(c.Request.Context(), owner, change)
	labelResponse(c, v, err)
}

func parseLabelQuery(c *gin.Context) (store.LabelQuery, error) {
	include, err := parseBoolQuery(c, "include_labels")
	if err != nil {
		return store.LabelQuery{}, err
	}
	none, err := parseBoolQuery(c, "unlabeled")
	if err != nil {
		return store.LabelQuery{}, err
	}
	return store.LabelQuery{
		Include:   include,
		Positive:  c.QueryArray("label"),
		Negative:  c.QueryArray("exclude_label"),
		Without:   c.QueryArray("without_label_group"),
		Unlabeled: none,
		SortGroup: c.Query("label_sort_group"),
		Order:     c.QueryArray("label_sort_order"),
		Revision:  c.Query("label_catalog_revision"),
		View:      c.Query("label_view"),
		GroupBy:   c.Query("label_group_by"),
		Bucket:    c.Query("label_bucket"),
	}, nil
}
func ApplySessionLabels(rows []contract.SessionPayload, labels store.LabelPage) {
	for i := range rows {
		v := labels.Members[rows[i].ID]
		rows[i].LabelRootID = v.RootID
		rows[i].LabelRevision = v.Revision
		rows[i].SessionLabels = v.Labels
		rows[i].LabelSortKey = v.Key
		rows[i].LabelLastActivityAt = labels.LastActivityAt[rows[i].ID]
	}
}
