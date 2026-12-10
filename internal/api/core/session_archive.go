package core

import (
	"errors"
	"net/http"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/gin-gonic/gin"
)

// ArchiveSession removes one session from default catalog listings. A live
// session is refused unless the request opts into stopping it first.
func (h *BaseHandlers) ArchiveSession(c *gin.Context) {
	h.setSessionArchived(c, true)
}

// UnarchiveSession restores one session to default catalog listings.
func (h *BaseHandlers) UnarchiveSession(c *gin.Context) {
	h.setSessionArchived(c, false)
}

func (h *BaseHandlers) setSessionArchived(c *gin.Context, archived bool) {
	archiver, ok := h.Sessions.(SessionArchiveManager)
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("api: session archive manager is required"))
		return
	}
	scope, sessionID, existing, ok := h.routeScopedSessionInWorkspace(c)
	if !ok {
		return
	}
	operation := "subagent.unarchive"
	if archived {
		operation = "subagent.archive"
	}
	if !h.authorizeSubagentChildMutation(c, existing, operation) {
		return
	}
	var err error
	policy := contract.SessionProcessPolicy(c.Query("processes"))
	if archived && !h.prepareProcessPolicy(c, policy) {
		return
	}
	withChildren := false
	if archived {
		if withChildren, err = parseBoolQuery(c, withChildrenQuery); err != nil {
			h.respondError(c, http.StatusBadRequest, err)
			return
		}
	}
	if withChildren {
		h.archiveSessionTree(c, scope.SessionWorkspaceID(), existing, policy)
		return
	}
	var info *session.Info
	if archived {
		var stop bool
		stop, err = parseBoolQuery(c, "stop")
		if err != nil {
			h.respondError(c, http.StatusBadRequest, err)
			return
		}
		archive := archiver.Archive
		if stop || (existing.Lineage != nil && existing.Lineage.SpawnRole == store.SubagentSpawnRole) {
			archive = archiver.ArchiveWithStop
		}
		info, err = archive(c.Request.Context(), scope.SessionWorkspaceID(), sessionID)
	} else {
		info, err = archiver.Unarchive(c.Request.Context(), scope.SessionWorkspaceID(), sessionID)
	}
	if err != nil {
		if archived {
			h.continueProcessCleanup(sessionID, policy, err)
		}
		h.respondError(c, StatusForSessionError(err), err)
		return
	}
	if archived && !h.finishProcessPolicy(c, existing, policy) {
		return
	}
	h.respondArchivedSession(c, info)
}

func (h *BaseHandlers) respondArchivedSession(c *gin.Context, info *session.Info) {
	payload, err := h.sessionPayloadWithOptionalHealth(c.Request.Context(), info, false)
	if err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return
	}
	c.JSON(http.StatusOK, contract.SessionResponse{Session: payload})
}
