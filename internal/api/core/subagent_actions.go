package core

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/uilocale"
	"github.com/compozy/compozy/internal/workspaceaccess"
	"github.com/gin-gonic/gin"
)

func (h *BaseHandlers) ArchiveSubagent(c *gin.Context) {
	h.setSubagentArchived(c, "subagent.archive", true)
}

func (h *BaseHandlers) UnarchiveSubagent(c *gin.Context) {
	h.setSubagentArchived(c, "subagent.unarchive", false)
}

func (h *BaseHandlers) setSubagentArchived(c *gin.Context, operation string, archived bool) {
	row, ok := h.authorizedSubagent(c, true)
	if !ok {
		return
	}
	actor, ok := h.subagentMutationActor(c, row.WorkspaceID, operation)
	if !ok {
		return
	}
	ctx, cancel := sessionChangeContext(c)
	defer cancel()
	result, err := h.Subagents.SetArchived(ctx, actor, row.WorkspaceID, row.ID, archived)
	h.respondSubagentMutation(c, &result, err)
}

func (h *BaseHandlers) RenameSubagent(c *gin.Context) {
	row, ok := h.authorizedSubagent(c, true)
	if !ok {
		return
	}
	actor, ok := h.subagentMutationActor(c, row.WorkspaceID, "subagent.rename")
	if !ok {
		return
	}
	var request contract.SubagentRenameRequest
	if err := decodeStrictJSONBody(c, &request); err != nil {
		subagentError(c, http.StatusBadRequest, cmdPaletteInvalidRequestError, "Invalid subagent rename request.")
		return
	}
	result, err := h.Subagents.Rename(c.Request.Context(), actor, row.WorkspaceID, row.ID, request.Title)
	h.respondSubagentMutation(c, &result, err)
}

func (h *BaseHandlers) respondSubagentMutation(c *gin.Context, row *session.Subagent, err error) {
	if err != nil {
		h.respondSubagentError(c, err)
		return
	}
	c.JSON(http.StatusOK, contract.LocalizedSubagent(row, uilocale.FromRequest(c.Request)))
}

func (h *BaseHandlers) subagentMutationActor(
	c *gin.Context,
	workspaceID, operation string,
) (session.SubagentActor, bool) {
	credentials := agentCallerCredentialsFromRequest(c)
	if !hasAgentCallerIdentityCredentials(credentials) {
		return session.SubagentActor{Kind: session.SubagentActorOperator}, true
	}
	caller, err := h.resolveAgentCallerForWorkspace(
		c.Request.Context(),
		credentials,
		operation,
		cmp.Or(strings.TrimSpace(workspaceID), workspaceaccess.UserSelector),
	)
	if err != nil {
		h.respondError(c, StatusForAgentIdentityError(err), err)
		return session.SubagentActor{}, false
	}
	return session.SubagentActor{
		Kind: session.SubagentActorAgent,
		ID:   caller.Session.ID,
		Caller: &session.SubagentCaller{
			WorkspaceID: caller.Session.WorkspaceID,
			SessionID:   caller.Session.ID,
			AgentName:   caller.Session.AgentName,
		},
	}, true
}

func (h *BaseHandlers) authorizeSubagentChildMutation(c *gin.Context, child *session.Info, operation string) bool {
	if child.Lineage == nil || child.Lineage.SpawnRole != store.SubagentSpawnRole {
		return true
	}
	actor, ok := h.subagentMutationActor(c, child.WorkspaceID, operation)
	if !ok {
		return false
	}
	if actor.Kind == session.SubagentActorOperator ||
		(actor.Caller != nil && actor.Caller.SessionID == child.Lineage.ParentSessionID) {
		return true
	}
	h.respondError(c, http.StatusNotFound, session.ErrSessionNotFound)
	return false
}

func isSubagentActionConflict(err error) bool {
	return subagentActionErrorCode(err) != ""
}

func subagentActionErrorCode(err error) string {
	switch {
	case errors.Is(err, store.ErrSubagentArchiveRequiresSettled):
		return "subagent_archive_requires_settled"
	case errors.Is(err, store.ErrSubagentUnarchiveParentArchived):
		return "subagent_unarchive_parent_archived"
	case errors.Is(err, store.ErrSubagentNotArchivable):
		return "subagent_not_archivable"
	case errors.Is(err, store.ErrSubagentNotRenamable):
		return "subagent_not_renamable"
	default:
		return ""
	}
}

func (h *BaseHandlers) ReturnSubagent(c *gin.Context) {
	row, ok := h.authorizedSubagent(c, true)
	if !ok {
		return
	}
	actor, ok := h.subagentMutationActor(c, row.WorkspaceID, "subagent.return")
	if !ok {
		return
	}
	if actor.Caller != nil && actor.Caller.SessionID != row.ParentSessionID {
		h.respondSubagentError(c, session.ErrSubagentNotFound)
		return
	}
	service, ok := h.Subagents.(interface {
		RetryReturn(context.Context, string, string) (session.Subagent, error)
	})
	if !ok {
		subagentError(c, http.StatusServiceUnavailable, "feature_unavailable", "Subagent returns are unavailable.")
		return
	}
	ctx, cancel := sessionChangeContext(c)
	defer cancel()
	result, err := service.RetryReturn(ctx, row.WorkspaceID, row.ID)
	switch {
	case errors.Is(err, session.ErrReturnExpired):
		subagentError(
			c,
			http.StatusConflict,
			"return_expired",
			"The computer no longer keeps this return. Its worktree can still have the commits.",
		)
	case errors.Is(err, session.ErrReturnNotNeeded):
		subagentError(c, http.StatusConflict, "return_not_needed", "No subagent return needs a retry.")
	case err != nil:
		h.respondSubagentError(c, err)
	default:
		c.JSON(http.StatusAccepted, contract.LocalizedSubagent(&result, uilocale.FromRequest(c.Request)))
	}
}
