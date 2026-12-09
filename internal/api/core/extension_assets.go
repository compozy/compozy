package core

import (
	"bytes"
	"errors"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/agentidentity"
	"github.com/compozy/compozy/internal/extensionassets"
	"github.com/compozy/compozy/internal/sessionpanel"
	"github.com/gin-gonic/gin"
)

const ExtensionAssetRoute = "/workspaces/:workspace_id/extensions/:extension/assets/:asset"

func (h *BaseHandlers) ReadExtensionAsset(c *gin.Context) {
	switch strings.ToLower(strings.TrimSpace(c.GetHeader("Sec-Fetch-Site"))) {
	case "cross-site", "same-site":
		respondSessionPanel(c, 0, nil, &sessionpanel.PanelError{
			Status: http.StatusForbidden, Code: "forbidden", Message: "cross-origin asset fetch not allowed",
		})
		return
	}
	workspace, ok := h.resolveWorkspaceScope(c)
	if !ok {
		return
	}
	profile, err := h.resolveProfileReadSelectionForWorkspace(c, workspace.RegistryID)
	if err != nil {
		h.respondProfileReadScopeError(c, err)
		return
	}
	scope := extensionassets.Scope{
		Home: h.HomePaths, Extension: c.Param("extension"), Workspace: workspace.RegistryID,
		Profile: profile.Scope.ProfileID,
	}
	data, media, err := scope.Read(c.Param("asset"))
	if err != nil {
		respondSessionPanel(c, 0, nil, extensionAssetError(err))
		return
	}
	c.Header("Content-Type", media)
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "sandbox; default-src 'none'")
	c.Header("Cross-Origin-Resource-Policy", "same-origin")
	c.Header("Cache-Control", "private, immutable")
	c.Header("Referrer-Policy", "no-referrer")
	c.Writer.Header().Add("Vary", strings.Join([]string{
		"Authorization", "Cookie", "Sec-Fetch-Site", agentidentity.HeaderAgent, agentidentity.HeaderSessionID,
	}, ", "))
	http.ServeContent(c.Writer, c.Request, "", time.Time{}, bytes.NewReader(data))
}

func extensionAssetError(err error) *sessionpanel.PanelError {
	switch {
	case errors.Is(err, extensionassets.ErrType), errors.Is(err, extensionassets.ErrTooLarge):
		return &sessionpanel.PanelError{
			Status: http.StatusUnsupportedMediaType, Code: "asset_type_not_allowed",
			Message: "asset must be a PNG, JPEG, WebP or GIF image of at most 10 MiB",
		}
	case errors.Is(err, extensionassets.ErrNotFound), errors.Is(err, fs.ErrNotExist):
		return &sessionpanel.PanelError{
			Status:  http.StatusNotFound,
			Code:    "asset_not_found",
			Message: "asset not found",
		}
	default:
		return &sessionpanel.PanelError{
			Status: http.StatusInternalServerError, Code: "asset_unavailable", Message: "asset unavailable",
		}
	}
}
