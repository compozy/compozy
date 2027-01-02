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
	httpHost, httpPort := h.Config.HTTP.Endpoint(h.HTTPPortValue())
	var readiness *contract.DaemonReadinessPayload
	if reader, ok := h.DrainController.(DaemonReadinessReporter); ok {
		readiness = reader.DaemonReadiness()
	}
	capabilities := []string{
		contract.CapabilityCredentials,
		contract.CapabilityFollowUpRequestID,
		contract.CapabilitySessionRows,
		contract.CapabilityToolDetails,
	}
	if h.AgentInstances != nil && h.AgentInstances.Moves != nil {
		capabilities = append(capabilities, remoteproto.AgentInstanceMoveProtocol)
	}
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
			HTTPHost:    httpHost,
			HTTPPort:    httpPort,
			UserHomeDir: h.daemonUserHomeDir(),
			OS:          runtime.GOOS,
			Version:     strings.TrimSpace(version.Current().Version),
			Readiness:   readiness,
		},
	})
}
