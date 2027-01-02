package core

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/gin-gonic/gin"
)

// SessionPresence acquires, renews, or releases one operator presence lease.
func (h *BaseHandlers) SessionPresence(c *gin.Context) {
	if !h.requireOperatorSurface(c, "presence") {
		return
	}
	manager, ok := h.Sessions.(SessionAttentionManager)
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("api: session attention is required"))
		return
	}
	var request contract.SessionPresenceRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		h.respondError(c, http.StatusBadRequest, err)
		return
	}
	request.LeaseID = strings.TrimSpace(request.LeaseID)
	if !request.Visible && request.LeaseID == "" {
		h.respondError(c, http.StatusBadRequest, errors.New("api: presence lease_id is required for release"))
		return
	}
	sessionID, ok := h.RequireRouteSessionInWorkspace(c)
	if !ok {
		return
	}
	leaseID, err := manager.SessionPresence(c.Request.Context(), sessionID, request.LeaseID, request.Visible)
	if err != nil {
		h.respondError(c, statusForPresenceError(err), err)
		return
	}
	if request.Visible && request.LeaseID == "" {
		c.JSON(http.StatusOK, contract.SessionPresenceResponse{LeaseID: leaseID})
		return
	}
	c.Status(http.StatusNoContent)
}

// ListSessionInteractions lists sanitized actionable interactions for one session.
func (h *BaseHandlers) ListSessionInteractions(c *gin.Context) {
	if !h.authorizeSessionInteractionDiscovery(c) {
		return
	}
	manager, ok := h.Sessions.(SessionAttentionManager)
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("api: session attention is required"))
		return
	}
	sessionID, ok := h.RequireRouteSessionInWorkspace(c)
	if !ok {
		return
	}
	statuses := c.QueryArray("status")
	descendants := false
	if value, present := c.GetQuery("descendants"); present {
		parsed, err := strconv.ParseBool(value)
		if err != nil {
			h.respondError(c, http.StatusBadRequest, errors.New("api: descendants must be a boolean"))
			return
		}
		descendants = parsed
	}
	var interactions []store.PendingInteraction
	var err error
	if descendants {
		reader, ok := h.Sessions.(SessionDescendantInteractionManager)
		if !ok {
			h.respondError(c, http.StatusServiceUnavailable, errors.New("api: descendant interactions are required"))
			return
		}
		interactions, err = reader.DescendantPendingInteractions(c.Request.Context(), sessionID, statuses)
	} else {
		interactions, err = manager.PendingInteractions(c.Request.Context(), sessionID, statuses)
	}
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, store.ErrSessionNotFound) || errors.Is(err, session.ErrSessionNotFound) {
			status = http.StatusNotFound
		} else if errors.Is(err, store.ErrPendingInteractionStatusInvalid) {
			status = http.StatusBadRequest
		}
		h.respondError(c, status, err)
		return
	}
	h.setResolverViewer(c)
	c.JSON(http.StatusOK, contract.SessionInteractionsResponse{
		Interactions: VisibleInteractionPayloads(c.Request.Context(), interactions),
	})
}

func (h *BaseHandlers) authorizeSessionInteractionDiscovery(c *gin.Context) bool {
	credentials := agentCallerCredentialsFromRequest(c)
	if !hasAgentCallerIdentityCredentials(credentials) {
		return true
	}
	_, err := h.resolveAgentCallerForWorkspace(
		c.Request.Context(),
		credentials,
		"session.interactions",
		workspaceRefFromRoute(c),
	)
	if err != nil {
		h.respondError(c, StatusForAgentIdentityError(err), err)
		return false
	}
	return true
}

// SessionAttentionSummary returns exact operator-wide attention counts.
func (h *BaseHandlers) SessionAttentionSummary(c *gin.Context) {
	if !h.requireOperatorSurface(c, "attention summary") {
		return
	}
	manager, ok := h.Sessions.(SessionAttentionManager)
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, errors.New("api: session attention is required"))
		return
	}
	query := session.ListQuery{ReadScope: store.ReadScope{AllProfiles: true}, AllWorkspaces: true}
	_, instanceErr := h.instanceFacets(c, &query, false)
	if instanceErr != nil && c.Writer.Written() {
		return
	}
	summary, err := manager.AttentionSummary(c.Request.Context(), query.ReadScope, query.InstanceSignals)
	if err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}
	if instanceErr != nil {
		// Preserve the independent attention counts. The tray can use its scoped facets fallback.
		slog.WarnContext(c.Request.Context(), "session working profiles unavailable", "error", instanceErr)
		summary.WorkingProfileIDs = nil
	}
	workspaces := make([]contract.WorkspaceAttentionSummaryPayload, 0, len(summary.ByWorkspace))
	for _, workspace := range summary.ByWorkspace {
		workspaces = append(workspaces, contract.WorkspaceAttentionSummaryPayload{
			WorkspaceID: workspace.WorkspaceID,
			NeedsYou:    workspace.NeedsYou,
			Finished:    workspace.Finished,
		})
	}
	approvals := make([]contract.TerminalApprovalCountPayload, 0, len(summary.TerminalApprovals))
	for _, approval := range summary.TerminalApprovals {
		approvals = append(approvals, contract.TerminalApprovalCountPayload{
			WorkspaceID: approval.WorkspaceID, ProfileID: approval.ProfileID, Count: approval.Count,
		})
	}
	c.JSON(http.StatusOK, contract.SessionAttentionSummaryPayload{
		WorkingProfileIDs: summary.WorkingProfileIDs,
		TerminalApprovals: approvals,
		NeedsYou:          summary.NeedsYou, Finished: summary.Finished, ByWorkspace: workspaces,
	})
}

func statusForPresenceError(err error) int {
	switch {
	case errors.Is(err, session.ErrSessionPresenceLeaseNotFound), errors.Is(err, store.ErrSessionNotFound):
		return http.StatusNotFound
	case errors.Is(err, session.ErrSessionPresenceLeaseMismatch):
		return http.StatusConflict
	default:
		return StatusForSessionError(err)
	}
}

// MarkSessionNoticeSeen cancels only the alert that the operator saw.
func (h *BaseHandlers) MarkSessionNoticeSeen(c *gin.Context) {
	if !projectOperator(c) {
		c.JSON(
			http.StatusForbidden,
			contract.ErrorPayload{Code: personOnlyErrorCode, Error: "Only the operator can mark a notice as seen."},
		)
		return
	}
	id, ok := h.RequireRouteSessionInWorkspace(c)
	if !ok {
		return
	}
	var request contract.SessionNoticeSeenRequest
	if err := decodeStrictJSONBody(c, &request); err != nil {
		h.respondError(c, http.StatusBadRequest, err)
		return
	}
	if strings.TrimSpace(request.NoticeID) == "" {
		h.respondError(c, http.StatusBadRequest, responseMessageError("Specify a notice ID."))
		return
	}
	manager, ok := h.Sessions.(interface {
		MarkNoticeSeen(context.Context, string, string) error
	})
	if !ok {
		h.respondError(c, http.StatusServiceUnavailable, responseMessageError("The notice store is unavailable."))
		return
	}
	if err := manager.MarkNoticeSeen(c.Request.Context(), id, request.NoticeID); err != nil {
		h.respondError(c, http.StatusInternalServerError, err)
		return
	}
	c.Status(http.StatusNoContent)
}
