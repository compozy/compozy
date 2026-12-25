package core

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	attachmentspkg "github.com/compozy/compozy/internal/attachments"
	"github.com/compozy/compozy/internal/remotehost"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
	"github.com/gin-gonic/gin"
)

var mobileImageMIMETypes = []string{
	attachmentspkg.MIMEImagePNG,
	attachmentspkg.MIMEImageJPEG,
	attachmentspkg.MIMEImageWebP,
}

// mobileImageUpload reports whether the uploaded bytes are a PNG, JPEG, or WebP image.
// The type comes from the bytes, never from the file name or the request headers.
func mobileImageUpload(name string, data []byte) bool {
	mime, kind, _, _, err := attachmentspkg.SniffMIME(data, name)
	return err == nil && kind == attachmentspkg.KindImage && slices.Contains(mobileImageMIMETypes, mime)
}

// workspaceRegistrationOnly reports whether a workspace read answers without its related collections.
// A phone always gets the registration, because agent and provider definitions are settings data.
func workspaceRegistrationOnly(c *gin.Context) (bool, error) {
	requested, err := parseBoolQuery(c, "registration_only")
	return requested || MobileRequest(c.Request.Context()), err
}

// admitMobileUpload refuses a phone upload that is not an image before anything is stored.
func admitMobileUpload(c *gin.Context, name string, data []byte) bool {
	if !MobileRequest(c.Request.Context()) || mobileImageUpload(name, data) {
		return true
	}
	RespondRemoteError(c, remotehost.ErrAttachmentTypeNotAllowedForDeviceKind)
	return false
}

// admitMobilePromptAttachments accepts phone prompt attachments only when each one is an
// image already stored in the same session.
func (h *BaseHandlers) admitMobilePromptAttachments(
	c *gin.Context,
	sessionID string,
	refs []contract.PromptAttachmentRef,
) bool {
	if len(refs) == 0 || !MobileRequest(c.Request.Context()) {
		return true
	}
	refuse := func() bool {
		RespondRemoteError(c, remotehost.FieldNotAllowedForDeviceKind("attachments"))
		return false
	}
	if h.SessionAttachments == nil {
		return refuse()
	}
	scope, ok := h.resolveWorkspaceScope(c)
	if !ok {
		return false
	}
	for _, ref := range refs {
		reader, stored, err := h.SessionAttachments.Open(
			c.Request.Context(), scope.SessionWorkspaceID(), sessionID, strings.TrimSpace(ref.ID),
		)
		if err == nil && reader != nil {
			err = reader.Close()
		}
		switch {
		case errors.Is(err, attachmentspkg.ErrNotFound), errors.Is(err, attachmentspkg.ErrInvalidID):
			return refuse()
		case err != nil:
			h.respondError(
				c, statusForSessionAttachmentError(err), fmt.Errorf("open prompt attachment: %w", err),
			)
			return false
		}
		if stored.Kind != attachmentspkg.KindImage || !slices.Contains(mobileImageMIMETypes, stored.MIMEType) {
			return refuse()
		}
	}
	return true
}

// admitMobileCreateSession accepts a phone session only for a workspace that
// GET /api/mobile/session-options offers, with an agent that it offers for that workspace.
func (h *BaseHandlers) admitMobileCreateSession(c *gin.Context, req contract.CreateSessionRequest) bool {
	if !MobileRequest(c.Request.Context()) {
		return true
	}
	workspaces, err := h.mobileWorkspaces(c.Request.Context())
	if err != nil {
		h.respondError(c, StatusForWorkspaceError(err), err)
		return false
	}
	workspaceID := mobileWorkspaceID(workspaces, strings.TrimSpace(req.Workspace))
	if workspaceID == "" {
		RespondRemoteError(c, remotehost.FieldNotAllowedForDeviceKind("workspace"))
		return false
	}
	agentName := strings.TrimSpace(req.AgentName)
	return agentName == "" || h.admitMobileAgent(c, workspaceID, agentName)
}

// mobileWorkspaceID finds a workspace by its ID, then by its name, as the session create does.
func mobileWorkspaceID(workspaces []workspacepkg.Workspace, ref string) string {
	if ref == "" {
		return ""
	}
	named := ""
	for _, workspace := range workspaces {
		switch ref {
		case workspace.ID:
			return workspace.ID
		case workspace.Name:
			named = workspace.ID
		}
	}
	return named
}

// admitMobileAgent refuses an agent that the workspace of the new session does not have.
func (h *BaseHandlers) admitMobileAgent(c *gin.Context, workspaceID, agentName string) bool {
	profileScope, profileName, err := h.agentResourceProfile(c)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return false
	}
	resolved, err := h.profileAgentEntries(c.Request.Context(), profileScope.ProfileID, profileName, workspaceID)
	if err != nil {
		h.respondError(c, StatusForWorkspaceError(err), err)
		return false
	}
	for i := range resolved.Entries {
		if strings.TrimSpace(resolved.Entries[i].Def.Name) == agentName {
			return true
		}
	}
	RespondRemoteError(c, remotehost.FieldNotAllowedForDeviceKind("agent_name"))
	return false
}
