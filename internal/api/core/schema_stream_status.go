package core

import (
	"context"
	"runtime"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/observe"
	"github.com/compozy/compozy/internal/store"
	versionpkg "github.com/compozy/compozy/internal/version"
)

// SchemaStreamStatusReader reads the daemon-global migration streams exposed by status.
type SchemaStreamStatusReader interface {
	SchemaStreamStatuses(context.Context) ([]store.StreamStatus, error)
}

func (h *BaseHandlers) schemaStreamStatusPayloads(ctx context.Context) ([]contract.SchemaStreamStatus, error) {
	payloads := make([]contract.SchemaStreamStatus, 0)
	if h.SchemaStreams == nil {
		return payloads, nil
	}

	statuses, err := h.SchemaStreams.SchemaStreamStatuses(ctx)
	if err != nil {
		return nil, err
	}
	payloads = make([]contract.SchemaStreamStatus, 0, len(statuses))
	for _, status := range statuses {
		payloads = append(payloads, contract.SchemaStreamStatus{
			Stream:       status.Stream,
			Version:      status.Version,
			AppliedCount: status.AppliedCount,
			SumDigest:    status.SumDigest,
		})
	}
	return payloads, nil
}

func (h *BaseHandlers) daemonStatusPayload(
	ctx context.Context,
	health *observe.Health,
	totalSessions int,
	schemaStreams []contract.SchemaStreamStatus,
) contract.DaemonStatusPayload {
	activeSessions := 0
	version := ""
	if health != nil {
		activeSessions = health.ActiveSessions
		version = health.Version
	}
	httpPort := h.HTTPPortValue()
	if httpPort <= 0 {
		httpPort = h.Config.HTTP.Port
	}
	daemonStatus := statusStateRunning
	if h.DrainController != nil && h.DrainController.DrainState() == contract.DrainStateDraining {
		daemonStatus = string(contract.DrainStateDraining)
	}
	var readiness *contract.DaemonReadinessPayload
	if reporter, ok := h.DrainController.(DaemonReadinessReporter); ok {
		readiness = reporter.DaemonReadiness()
	}
	var awake *bool
	if reporter, ok := h.DrainController.(interface{ KeepAwakeActive() bool }); ok {
		awake = new(reporter.KeepAwakeActive())
	}
	return contract.DaemonStatusPayload{
		KeepAwakeActive: awake,
		Readiness:       readiness,
		Status:          daemonStatus,
		PID:             h.PID(),
		StartedAt:       h.StartedAt,
		Socket:          h.Config.Daemon.Socket,
		HTTPHost:        h.Config.HTTP.Host,
		HTTPPort:        httpPort,
		UserHomeDir:     h.daemonUserHomeDir(),
		OS:              runtime.GOOS,
		ActiveSessions:  activeSessions,
		TotalSessions:   totalSessions,
		Version:         version,
		MinAppVersion:   versionpkg.Current().MinAppVersion,
		SchemaStreams:   schemaStreams,
		RuntimeRestart:  h.runtimeRestartStatus(ctx),
	}
}

func (h *BaseHandlers) runtimeRestartStatus(ctx context.Context) *contract.RuntimeRestartPayload {
	if reporter, ok := h.SettingsUpdate.(interface {
		RuntimeRestartStatus(context.Context) *contract.RuntimeRestartPayload
	}); ok {
		return reporter.RuntimeRestartStatus(ctx)
	}
	return nil
}
