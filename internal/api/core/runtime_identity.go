package core

import (
	"net/http"
	"runtime"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/version"
	"github.com/gin-gonic/gin"
)

// GetRuntimeIdentity returns the bounded daemon identity shared by HTTP and UDS.
func (h *BaseHandlers) GetRuntimeIdentity(c *gin.Context) {
	httpPort := h.HTTPPortValue()
	if httpPort <= 0 {
		httpPort = h.Config.HTTP.Port
	}
	var readiness *contract.DaemonReadinessPayload
	if reader, ok := h.DrainController.(DaemonReadinessReporter); ok {
		readiness = reader.DaemonReadiness()
	}
	var capabilities []string
	if h.MoveCoordinator != nil {
		capabilities = append(
			capabilities,
			remoteproto.SessionMoveProtocol,
			remoteproto.SessionMoveAddDirTokensCapability,
		)
	}
	c.JSON(http.StatusOK, contract.RuntimeIdentityPayload{
		SchemaVersion: contract.StatusSchemaVersion,
		Capabilities:  capabilities,
		Daemon: contract.DaemonIdentityPayload{
			PID:         h.PID(),
			StartedAt:   h.StartedAt,
			HTTPHost:    strings.TrimSpace(h.Config.HTTP.Host),
			HTTPPort:    httpPort,
			UserHomeDir: h.daemonUserHomeDir(),
			OS:          runtime.GOOS,
			Version:     strings.TrimSpace(version.Current().Version),
			Readiness:   readiness,
		},
	})
}
