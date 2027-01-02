package core

import (
	"maps"

	"strings"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/api/contract"
	automationpkg "github.com/compozy/compozy/internal/automation"

	"github.com/compozy/compozy/internal/diagnostics"

	observepkg "github.com/compozy/compozy/internal/observe"

	"github.com/compozy/compozy/internal/store"
)

// ObserveHealthPayloadFromHealth converts the observer health snapshot into the shared payload.
func ObserveHealthPayloadFromHealth(health *observepkg.Health) contract.ObserveHealthPayload {
	if health == nil {
		return contract.ObserveHealthPayload{}
	}
	return contract.ObserveHealthPayload{
		Status:             health.Status,
		Reasons:            observeHealthReasonPayloads(health.Reasons),
		UptimeSeconds:      health.UptimeSeconds,
		ActiveSessions:     health.ActiveSessions,
		ActiveAgents:       health.ActiveAgents,
		GlobalDBSizeBytes:  health.GlobalDBSizeBytes,
		SessionDBSizeBytes: health.SessionDBSizeBytes,
		Persistence:        ObservePersistenceHealthPayloadFromHealth(health.Persistence),
		Retention:          ObserveRetentionHealthPayloadFromHealth(health.Retention),
		Failures:           ObserveFailureHealthPayloadFromHealth(health.Failures),
		AgentProbes:        AgentProbeHealthPayloadsFromACP(health.AgentProbes),
		Activities:         SessionActivityHealthPayloadsFromObserve(health.Activities),
		Version:            health.Version,
	}
}

func observeHealthReasonPayloads(reasons []observepkg.HealthReason) []contract.ObserveHealthReasonPayload {
	if len(reasons) == 0 {
		return nil
	}
	payloads := make([]contract.ObserveHealthReasonPayload, 0, len(reasons))
	for _, reason := range reasons {
		payloads = append(payloads, contract.ObserveHealthReasonPayload{
			Code: reason.Code, Severity: reason.Severity, Count: reason.Count,
			LastAt: optionalTime(reason.LastAt), Message: reason.Message,
		})
	}
	return payloads
}

// LoopExecutionHealthPayloadFromObserve converts observer Loop-execution health into the shared status payload.
func LoopExecutionHealthPayloadFromObserve(health observepkg.LoopExecutionHealth) contract.LoopExecutionHealthPayload {
	var byStatus map[string]int
	if len(health.ByStatus) > 0 {
		byStatus = make(map[string]int, len(health.ByStatus))
		for status, count := range health.ByStatus {
			byStatus[string(status)] = count
		}
	}
	return contract.LoopExecutionHealthPayload{
		Status:                 strings.TrimSpace(health.Status),
		QueueDepthTotal:        health.QueueDepthTotal,
		OldestQueuedAt:         optionalTime(health.OldestQueuedAt),
		OldestQueueAgeMilli:    health.OldestQueueAgeMilli,
		ActiveExecutions:       health.ActiveExecutions,
		ActiveOrphanExecutions: health.ActiveOrphanExecutions,
		StuckExecutions:        StuckLoopExecutionPayloadsFromObserve(health.StuckExecutions),
		ByStatus:               byStatus,
	}
}

// StuckLoopExecutionPayloadsFromObserve converts stuck Loop-execution diagnostics.
func StuckLoopExecutionPayloadsFromObserve(
	rows []observepkg.StuckLoopExecution,
) []contract.StuckLoopExecutionPayload {
	if len(rows) == 0 {
		return nil
	}
	payloads := make([]contract.StuckLoopExecutionPayload, 0, len(rows))
	for _, row := range rows {
		payloads = append(payloads, contract.StuckLoopExecutionPayload{
			ExecutionID: strings.TrimSpace(row.ExecutionID),
			LoopRunID:   strings.TrimSpace(row.LoopRunID),
			Kind:        strings.TrimSpace(string(row.Kind)),
			NodeID:      strings.TrimSpace(row.NodeID),
			Status:      strings.TrimSpace(string(row.Status)),
			OriginKind:  strings.TrimSpace(string(row.OriginKind)),
			SessionID:   strings.TrimSpace(row.SessionID),
			AgeMillis:   row.AgeMillis,
		})
	}
	return payloads
}

// SchedulerPauseHealthPayloadFromObserve converts observer scheduler pause state into the shared payload.
func SchedulerPauseHealthPayloadFromObserve(
	health observepkg.SchedulerPauseHealth,
) contract.SchedulerPauseHealthPayload {
	return contract.SchedulerPauseHealthPayload{
		Paused:    health.Paused,
		PausedBy:  strings.TrimSpace(health.PausedBy),
		PausedAt:  optionalTime(health.PausedAt),
		Reason:    strings.TrimSpace(health.Reason),
		UpdatedAt: optionalTime(health.UpdatedAt),
	}
}

// ObservePersistenceHealthPayloadFromHealth converts persistence health into the shared payload.
func ObservePersistenceHealthPayloadFromHealth(
	health observepkg.PersistenceHealth,
) contract.ObservePersistenceHealthPayload {
	return contract.ObservePersistenceHealthPayload{
		Status:             strings.TrimSpace(health.Status),
		GlobalDBSizeBytes:  health.GlobalDBSizeBytes,
		SessionDBSizeBytes: health.SessionDBSizeBytes,
	}
}

// ObserveRetentionHealthPayloadFromHealth converts retention health into the shared payload.
func ObserveRetentionHealthPayloadFromHealth(
	health observepkg.RetentionHealth,
) contract.ObserveRetentionHealthPayload {
	return contract.ObserveRetentionHealthPayload{
		Enabled:                  health.Enabled,
		RetentionDays:            health.RetentionDays,
		SweepIntervalSeconds:     health.SweepIntervalSeconds,
		LastSweepStatus:          strings.TrimSpace(health.LastSweepStatus),
		LastSweepAt:              cloneTimePtr(health.LastSweepAt),
		LastCutoffAt:             cloneTimePtr(health.LastCutoffAt),
		LastSweepError:           strings.TrimSpace(health.LastSweepError),
		DeletedEventSummaries:    health.DeletedEventSummaries,
		DeletedTokenStats:        health.DeletedTokenStats,
		DeletedTokenUsageDaily:   health.DeletedTokenUsageDaily,
		DeletedPermissionLogRows: health.DeletedPermissionLogRows,
	}
}

// ObserveFailureHealthPayloadFromHealth converts lifecycle failure health into
// the shared payload.
func ObserveFailureHealthPayloadFromHealth(
	health observepkg.FailureHealth,
) contract.ObserveFailureHealthPayload {
	payload := contract.ObserveFailureHealthPayload{
		Status: strings.TrimSpace(health.Status),
		Total:  health.Total,
	}
	if len(health.ByKind) > 0 {
		payload.ByKind = make(map[store.FailureKind]int, len(health.ByKind))
		maps.Copy(payload.ByKind, health.ByKind)
	}
	if len(health.Recent) > 0 {
		payload.Recent = make([]contract.SessionFailureHealthPayload, 0, len(health.Recent))
		for _, failure := range health.Recent {
			payload.Recent = append(payload.Recent, contract.SessionFailureHealthPayload{
				SessionID:       strings.TrimSpace(failure.SessionID),
				AgentName:       strings.TrimSpace(failure.AgentName),
				Provider:        strings.TrimSpace(failure.Provider),
				WorkspaceID:     strings.TrimSpace(failure.WorkspaceID),
				State:           strings.TrimSpace(failure.State),
				FailureKind:     failure.FailureKind,
				Summary:         diagnostics.RedactAndBound(failure.Summary, maxDiagnosticPayloadBytes),
				CrashBundlePath: diagnostics.RedactAndBound(failure.CrashBundlePath, maxDiagnosticPayloadBytes),
				UpdatedAt:       failure.UpdatedAt,
			})
		}
	}
	return payload
}

// AgentProbeHealthPayloadsFromACP converts downstream ACP probe results into
// the shared health payload.
func AgentProbeHealthPayloadsFromACP(probes []acp.ProbeResult) []contract.AgentProbeHealthPayload {
	if len(probes) == 0 {
		return nil
	}
	payloads := make([]contract.AgentProbeHealthPayload, 0, len(probes))
	for _, probe := range probes {
		payloads = append(payloads, contract.AgentProbeHealthPayload{
			AgentName:  strings.TrimSpace(probe.AgentName),
			Provider:   strings.TrimSpace(probe.Provider),
			Command:    diagnostics.RedactAndBound(probe.Command, maxDiagnosticPayloadBytes),
			Executable: strings.TrimSpace(probe.Executable),
			Status:     strings.TrimSpace(probe.Status),
			Error:      diagnostics.RedactAndBound(probe.Error, maxDiagnosticPayloadBytes),
			CheckedAt:  probe.CheckedAt,
			DurationMS: probe.DurationMS,
		})
	}
	return payloads
}

// SessionActivityHealthPayloadsFromObserve converts observer activity health
// rows into the shared health response payload.
func SessionActivityHealthPayloadsFromObserve(
	activities []observepkg.SessionActivityHealth,
) []contract.SessionActivityHealthPayload {
	if len(activities) == 0 {
		return nil
	}
	payloads := make([]contract.SessionActivityHealthPayload, 0, len(activities))
	for _, activity := range activities {
		payloads = append(payloads, contract.SessionActivityHealthPayload{
			SessionID:          strings.TrimSpace(activity.SessionID),
			TurnID:             strings.TrimSpace(activity.TurnID),
			TurnSource:         strings.TrimSpace(activity.TurnSource),
			TurnStartedAt:      cloneTimePtr(activity.TurnStartedAt),
			LastActivityAt:     cloneTimePtr(activity.LastActivityAt),
			LastActivityKind:   strings.TrimSpace(activity.LastActivityKind),
			LastActivityDetail: strings.TrimSpace(activity.LastActivityDetail),
			CurrentTool:        strings.TrimSpace(activity.CurrentTool),
			ToolCallID:         strings.TrimSpace(activity.ToolCallID),
			LastProgressAt:     cloneTimePtr(activity.LastProgressAt),
			IterationCurrent:   activity.IterationCurrent,
			IterationMax:       activity.IterationMax,
			IdleSeconds:        activity.IdleSeconds,
			ElapsedSeconds:     activity.ElapsedSeconds,
			Status:             strings.TrimSpace(activity.Status),
			StallState:         strings.TrimSpace(activity.StallState),
			StallReason:        strings.TrimSpace(activity.StallReason),
		})
	}
	return payloads
}

// AutomationHealthPayloadFromStatus converts manager status into the shared
// additive automation health block.
func AutomationHealthPayloadFromStatus(
	enabled bool,
	status automationpkg.ManagerStatus,
) contract.AutomationHealthPayload {
	return contract.AutomationHealthPayload{
		FailingPrechecks: status.FailingPrechecks, PrecheckResults: status.PrecheckResults,
		Enabled: enabled,
		Jobs: contract.AutomationResourceStatusPayload{
			Total:   status.Jobs.Total,
			Enabled: status.Jobs.Enabled,
		},
		Triggers: contract.AutomationResourceStatusPayload{
			Total:   status.Triggers.Total,
			Enabled: status.Triggers.Enabled,
		},
		SchedulerRunning: status.SchedulerRunning,
		NextFire:         status.NextFire,
		ScheduledJobs:    AutomationSchedulerStatePayloadsFromStates(status.ScheduledJobs),
	}
}

// WebhookDeliveryPayloadFromResult converts a webhook trigger dispatch result
// into the shared response payload.
func WebhookDeliveryPayloadFromResult(result automationpkg.TriggerResult) contract.WebhookDeliveryPayload {
	return contract.WebhookDeliveryPayload{
		Matched: result.Matched,
		Runs:    RunPayloadsFromRuns(result.Runs),
	}
}
