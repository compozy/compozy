package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/worktree"
	"github.com/gin-gonic/gin"
)

// GetSessionByID returns one session snapshot without requiring the caller to know its workspace.
func (h *BaseHandlers) GetSessionByID(c *gin.Context) {
	c.Request = c.Request.WithContext(h.toolReadContext(c.Request.Context()))
	readScope, err := h.resolveProfileReadScope(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	sessionID := strings.TrimSpace(c.Param("session_id"))
	if sessionID == "" {
		sessionID = strings.TrimSpace(c.Param("id"))
	}
	if sessionID == "" {
		h.respondError(c, http.StatusBadRequest, fmt.Errorf("%s: session_id path is required", h.transportName()))
		return
	}
	info, err := h.Sessions.Status(c.Request.Context(), sessionID)
	if err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return
	}
	if !h.requireSessionInProfile(c, info, readScope) {
		return
	}
	includeHealth, err := parseBoolQuery(c, "include_health")
	if err != nil {
		h.respondError(c, http.StatusBadRequest, err)
		return
	}
	skipMCPSummary, err := parseBoolQuery(c, "skip_mcp_summary")
	if err != nil {
		h.respondError(c, http.StatusBadRequest, err)
		return
	}
	payload, err := h.sessionPayloadWithOptionalHealth(c.Request.Context(), info, includeHealth)
	if err != nil {
		h.respondError(c, StatusForHeartbeatError(err), err)
		return
	}
	if info.State == session.StateOrphaned {
		payload.Diagnostics = append(payload.Diagnostics, SessionDirectoryMissingDiagnostics(info.ID)...)
	}
	h.withSessionWorkingDir(c.Request.Context(), &payload)
	if err := h.withSessionFolder(c.Request.Context(), &payload); err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return
	}
	if err := h.withInstanceThreadMain(c.Request.Context(), &payload); err != nil {
		h.respondError(c, StatusForSessionError(err), err)
		return
	}
	if !skipMCPSummary {
		if err := h.withSessionMCPSummary(c.Request.Context(), &payload); err != nil {
			h.respondError(c, StatusForSessionError(err), err)
			return
		}
	}

	c.JSON(http.StatusOK, contract.SessionResponse{Session: payload})
}

// withSessionWorkingDir decorates a single-session detail read with the daemon-resolved
// working directory. A resolution failure omits the field and never fails the read.
func (h *BaseHandlers) withSessionWorkingDir(ctx context.Context, payload *contract.SessionPayload) {
	if h.Sessions == nil || payload == nil || payload.ID == "" {
		return
	}
	dir, err := h.Sessions.WorkingDir(ctx, payload.ID)
	if err != nil {
		if payload.WorktreeID != "" && errors.Is(err, worktree.ErrMissing) {
			payload.WorktreeMissing = true
			if h.Worktrees != nil {
				item, lookupErr := h.Worktrees.Resolve(ctx, payload.WorkspaceID, payload.WorktreeID)
				if lookupErr == nil && item != nil && item.ID == payload.WorktreeID &&
					item.ProfileID == payload.ProfileID {
					payload.WorktreeName = item.Name
				}
			}
			return
		}
		h.Logger.Debug("api: session working directory unavailable", "session_id", payload.ID, "error", err)
		return
	}
	payload.WorkingDir = dir
}

// sessionFolderReader reads the folder that holds one session.
type sessionFolderReader interface {
	SessionFolderID(ctx context.Context, sessionID string) (string, error)
}

// withSessionFolder decorates a single-session detail read with the folder that holds the
// session, like catalog rows. An omitted folder_id always means the workspace root: a failed
// placement read fails the detail read, as it fails a catalog page, so clients never read an
// unknown placement as the root.
func (h *BaseHandlers) withSessionFolder(ctx context.Context, payload *contract.SessionPayload) error {
	reader, ok := h.Sessions.(sessionFolderReader)
	if !ok || payload == nil || payload.ID == "" {
		return nil
	}
	folderID, err := reader.SessionFolderID(ctx, payload.ID)
	if err != nil {
		return fmt.Errorf("api: read folder for session %q: %w", payload.ID, err)
	}
	payload.FolderID = folderID
	return nil
}

// instanceThreadMainReader names the main of the always-on thread that holds a session.
type instanceThreadMainReader interface {
	InstanceThreadMainSessionID(ctx context.Context, sessionID string) (string, error)
}

// withInstanceThreadMain decorates a single-session detail read with the main of the always-on
// thread that holds the session, by the catalog's instance_threads membership, so clients need
// not walk ancestors a deleted continuation no longer serves. Without always-on instances it is
// empty; an instance store that cannot answer leaves it unset, and a failed read fails the detail
// read like the folder placement.
func (h *BaseHandlers) withInstanceThreadMain(ctx context.Context, payload *contract.SessionPayload) error {
	if payload == nil || payload.ID == "" {
		return nil
	}
	mainID := ""
	if h.AgentInstances != nil && h.AgentInstances.Store != nil {
		reader, ok := h.AgentInstances.Store.(instanceThreadMainReader)
		if !ok {
			return nil
		}
		id, err := reader.InstanceThreadMainSessionID(ctx, payload.ID)
		if err != nil {
			return fmt.Errorf("api: read always-on thread main for session %q: %w", payload.ID, err)
		}
		mainID = id
	}
	payload.InstanceThreadMainSessionID = &mainID
	return nil
}
