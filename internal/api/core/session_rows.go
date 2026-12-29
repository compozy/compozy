package core

import (
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/gin-gonic/gin"
)

func (h *BaseHandlers) ListSessionRows(c *gin.Context) {
	h.listSessionCatalog(c, true)
}

func requestedSessionIDs(c *gin.Context) []string {
	values := c.QueryArray("session_id")
	if len(values) > session.MaxListLimit {
		c.JSON(http.StatusBadRequest, contract.ErrorPayload{
			Code: "session_ids_limit", Error: "Specify up to 100 session IDs.",
		})
		return nil
	}
	seen := make(map[string]bool, len(values))
	ids := make([]string, 0, len(values))
	for _, value := range values {
		id := strings.TrimSpace(value)
		if id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		c.JSON(http.StatusBadRequest, contract.ErrorPayload{
			Code: "session_ids_required", Error: "Specify at least one session ID.",
		})
	}
	return ids
}

func sessionRowsQuery(scope *session.ListQuery, ids []string) session.ListQuery {
	query := session.ListQuery{
		ReadScope: scope.ReadScope, AllWorkspaces: scope.AllWorkspaces,
		WorkspaceID: scope.WorkspaceID, WorkspaceIDs: scope.WorkspaceIDs,
		RowIDs: ids, Limit: len(ids), SkipTotal: true,
		OmitPermissionPolicy: scope.OmitPermissionPolicy,
		InstanceThreads:      store.SessionInstanceThreadsInclude,
		Archive:              session.ArchiveInclude, Later: session.LaterInclude,
	}
	if scope.Facets != nil && scope.Facets.WorkspaceMatch != "" {
		query.Facets = &store.SessionListFacets{
			WorkspaceMatch:    scope.Facets.WorkspaceMatch,
			WorkspaceScopeIDs: scope.Facets.WorkspaceScopeIDs,
		}
	}
	return query
}

func (h *BaseHandlers) respondSessionRows(
	c *gin.Context, page session.ListPage, ids []string, parts sessionRowParts,
) {
	byID := make(map[string]*session.Info, len(page.Sessions))
	for _, info := range page.Sessions {
		byID[info.ID] = info
	}
	infos := make([]*session.Info, 0, len(ids))
	missing := []string{}
	for _, id := range ids {
		if info := byID[id]; info != nil {
			infos = append(infos, info)
		} else {
			missing = append(missing, id)
		}
	}
	rows, err := h.sessionCatalogRows(c.Request.Context(), infos, page.Placements, parts)
	if err != nil {
		h.respondError(c, StatusForHeartbeatError(err), err)
		return
	}
	c.JSON(http.StatusOK, contract.SessionRowsResponse{Sessions: rows, Missing: missing})
}
