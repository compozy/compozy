package observe

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/diagnosticcontract"
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/store"
)

const (
	maxFailureHealthBytes = 2048

	// An older failure or an unused agent says nothing about the health of the daemon now.
	failureHealthWindow = 24 * time.Hour
	agentProbeUseWindow = 7 * 24 * time.Hour
	recentUseWindow     = 30 * 24 * time.Hour
	// Clients poll status each 10 seconds, and the windows are days long.
	recentUseCacheTTL = time.Minute

	healthReasonRetention     = "retention_sweep_failed"
	healthReasonFailurePrefix = "session_"
	healthReasonProbePrefix   = "agent_command_"
)

// HealthReason explains one part of the health status.
type HealthReason struct {
	Code     string    `json:"code"`
	Severity string    `json:"severity"`
	Count    int       `json:"count"`
	LastAt   time.Time `json:"last_at,omitzero"`
	// Message is a constant sentence. Its detail, when it has one, follows the first ": ".
	Message string `json:"message"`
}

type recentUseCacheEntry struct {
	valid    bool
	cachedAt time.Time
	uses     []store.SessionUse
}

func healthReasonStatus(reasons []HealthReason) string {
	for _, reason := range reasons {
		if reason.Severity != diagnosticcontract.SeverityInfo {
			return observeHealthStatusDegraded
		}
	}
	return observeHealthStatusOK
}

func retentionReasons(retention RetentionHealth) []HealthReason {
	if persistenceStatus(retention) == observeHealthStatusOK {
		return nil
	}
	reason := HealthReason{
		Code: healthReasonRetention, Severity: diagnosticcontract.SeverityWarn, Count: 1,
		Message: "The last cleanup of old records failed",
	}
	if retention.LastSweepAt != nil {
		reason.LastAt = retention.LastSweepAt.UTC()
	}
	if detail := strings.TrimSpace(retention.LastSweepError); detail != "" {
		reason.Message += ": " + diagnostics.RedactAndBound(detail, maxFailureHealthBytes)
	}
	return []HealthReason{reason}
}

// agentProbeReasons reports each command that a session start cannot run. A missing command degrades
// health only when a session used its agent or provider, because many installations never use it.
func agentProbeReasons(probes []acp.ProbeResult, uses []store.SessionUse, since time.Time) []HealthReason {
	var reasons []HealthReason
	for i := range probes {
		probe := &probes[i]
		status := strings.TrimSpace(probe.Status)
		if status == "" || status == acp.ProbeStatusOK {
			continue
		}
		severity, message := diagnosticcontract.SeverityWarn, "The command check did not pass"
		if status == acp.ProbeStatusMissing {
			message = "The command is not installed"
			if !probeTargetUsed(probe, uses, since) {
				severity, message = diagnosticcontract.SeverityInfo, "The command is not installed, and no recent session used it"
			}
		}
		name := strings.TrimSpace(probe.AgentName)
		if name == "" {
			name = strings.TrimSpace(probe.Provider)
		}
		code := healthReasonProbePrefix + status
		index := slices.IndexFunc(reasons, func(reason HealthReason) bool {
			return reason.Code == code && reason.Severity == severity
		})
		if index < 0 {
			reasons = append(reasons, HealthReason{
				Code: code, Severity: severity, Count: 1, LastAt: probe.CheckedAt, Message: message + ": " + name,
			})
			continue
		}
		reasons[index].Count++
		reasons[index].Message += ", " + name
	}
	return reasons
}

func probeTargetUsed(probe *acp.ProbeResult, uses []store.SessionUse, since time.Time) bool {
	agent, provider := strings.TrimSpace(probe.AgentName), strings.TrimSpace(probe.Provider)
	return slices.ContainsFunc(uses, func(use store.SessionUse) bool {
		if use.LastAt.Before(since) {
			return false
		}
		if agent != "" {
			return strings.TrimSpace(use.AgentName) == agent
		}
		return strings.TrimSpace(use.Provider) == provider
	})
}

// recentSessionUse caches the read, because it scans the session index.
func (o *Observer) recentSessionUse(ctx context.Context) ([]store.SessionUse, error) {
	now := o.now()
	o.recentUseMu.Lock()
	entry := o.recentUseCache
	o.recentUseMu.Unlock()
	if age := now.Sub(entry.cachedAt); entry.valid && age >= 0 && age < recentUseCacheTTL {
		return entry.uses, nil
	}
	uses, err := o.registry.SessionUseSince(ctx, store.ReadScope{AllProfiles: true}, now.Add(-recentUseWindow))
	if err != nil {
		return nil, fmt.Errorf("observe: read recent session use: %w", err)
	}
	o.recentUseMu.Lock()
	o.recentUseCache = recentUseCacheEntry{valid: true, cachedAt: now, uses: uses}
	o.recentUseMu.Unlock()
	return uses, nil
}

func (o *Observer) collectFailureHealth(ctx context.Context) (FailureHealth, []HealthReason, error) {
	scope := store.ReadScope{AllProfiles: true}
	summary, err := o.registry.SessionFailureSummary(ctx, scope)
	if err != nil {
		return FailureHealth{}, nil, fmt.Errorf("observe: read failure summary: %w", err)
	}
	window, err := o.registry.SessionFailuresSince(ctx, scope, o.now().Add(-failureHealthWindow))
	if err != nil {
		return FailureHealth{}, nil, fmt.Errorf("observe: read recent failures: %w", err)
	}
	var reasons []HealthReason
	for _, failure := range window {
		if !failureDegradesHealth(failure.Kind) {
			continue
		}
		reasons = append(reasons, HealthReason{
			Code: healthReasonFailurePrefix + string(failure.Kind), Severity: diagnosticcontract.SeverityWarn,
			Count: failure.Count, LastAt: failure.LastAt,
			Message: "Sessions failed in the last 24 hours: " + string(failure.Kind),
		})
	}
	health := FailureHealth{Status: healthReasonStatus(reasons), Total: summary.Total, ByKind: summary.ByKind}
	for i := range summary.Recent {
		info := &summary.Recent[i]
		failure := info.Failure.Normalize()
		health.Recent = append(health.Recent, SessionFailureHealth{
			SessionID:       strings.TrimSpace(info.ID),
			AgentName:       strings.TrimSpace(info.AgentName),
			Provider:        strings.TrimSpace(info.Provider),
			WorkspaceID:     strings.TrimSpace(info.WorkspaceID),
			State:           strings.TrimSpace(info.State),
			FailureKind:     failure.Kind,
			Summary:         diagnostics.RedactAndBound(failure.Summary, maxFailureHealthBytes),
			CrashBundlePath: diagnostics.RedactAndBound(failure.CrashBundlePath, maxFailureHealthBytes),
			UpdatedAt:       info.UpdatedAt,
		})
	}
	if health.Total == 0 {
		health.ByKind = nil
	}
	return health, reasons, nil
}

func failureDegradesHealth(kind store.FailureKind) bool {
	return kind != store.FailureCanceled
}
