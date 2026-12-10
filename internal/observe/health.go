package observe

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
)

const (
	healthTimeoutKey = "timeout"
)

const (
	sessionStateOrphaned               = "orphaned"
	sessionActivityHealthStatusActive  = "active"
	sessionActivityHealthStatusWarning = "warning"
	sessionActivityHealthStatusStalled = "stalled"
	observeHealthStatusOK              = "ok"
	observeHealthStatusDegraded        = "degraded"
)

// RuntimeSummary is the part of the health snapshot that the daemon reads from its live state.
type RuntimeSummary struct {
	UptimeSeconds  int64
	ActiveSessions int
	ActiveAgents   int
	Version        string
}

// Health is the daemon-local observability health snapshot.
type Health struct {
	Status string `json:"status"`
	// Reasons explains Status. A reason of severity info does not degrade it.
	Reasons []HealthReason `json:"reasons,omitempty"`
	// RecentUse lists the agents and providers with session activity in the last 30 days.
	RecentUse          []store.SessionUse      `json:"-"`
	UptimeSeconds      int64                   `json:"uptime_seconds"`
	ActiveSessions     int                     `json:"active_sessions"`
	ActiveAgents       int                     `json:"active_agents"`
	GlobalDBSizeBytes  int64                   `json:"global_db_size_bytes"`
	SessionDBSizeBytes int64                   `json:"session_db_size_bytes"`
	Persistence        PersistenceHealth       `json:"persistence"`
	Retention          RetentionHealth         `json:"retention"`
	Failures           FailureHealth           `json:"failures"`
	AgentProbes        []acp.ProbeResult       `json:"agent_probes,omitempty"`
	LoopExecutions     LoopExecutionHealth     `json:"loop_executions"`
	SchedulerPause     SchedulerPauseHealth    `json:"scheduler_pause"`
	Activities         []SessionActivityHealth `json:"activities,omitempty"`
	Version            string                  `json:"version"`
}

// FailureHealth summarizes persisted lifecycle failures across indexed sessions.
type FailureHealth struct {
	Status string                    `json:"status"`
	Total  int                       `json:"total"`
	ByKind map[store.FailureKind]int `json:"by_kind,omitempty"`
	Recent []SessionFailureHealth    `json:"recent,omitempty"`
}

// SessionFailureHealth is a compact, redacted lifecycle failure row.
type SessionFailureHealth struct {
	SessionID       string            `json:"session_id"`
	AgentName       string            `json:"agent_name,omitempty"`
	Provider        string            `json:"provider,omitempty"`
	WorkspaceID     string            `json:"workspace_id,omitempty"`
	State           string            `json:"state,omitempty"`
	FailureKind     store.FailureKind `json:"failure_kind"`
	Summary         string            `json:"summary,omitempty"`
	CrashBundlePath string            `json:"crash_bundle_path,omitempty"`
	UpdatedAt       time.Time         `json:"updated_at"`
}

// PersistenceHealth captures store health that later hardening tracks can extend
// without overloading unrelated API payloads.
type PersistenceHealth struct {
	Status             string `json:"status"`
	GlobalDBSizeBytes  int64  `json:"global_db_size_bytes"`
	SessionDBSizeBytes int64  `json:"session_db_size_bytes"`
}

// SessionActivityHealth captures the active runtime supervision state exposed
// through the daemon health view.
type SessionActivityHealth struct {
	SessionID          string     `json:"session_id"`
	TurnID             string     `json:"turn_id,omitempty"`
	TurnSource         string     `json:"turn_source,omitempty"`
	TurnStartedAt      *time.Time `json:"turn_started_at,omitempty"`
	LastActivityAt     *time.Time `json:"last_activity_at,omitempty"`
	LastActivityKind   string     `json:"last_activity_kind,omitempty"`
	LastActivityDetail string     `json:"last_activity_detail,omitempty"`
	CurrentTool        string     `json:"current_tool,omitempty"`
	ToolCallID         string     `json:"tool_call_id,omitempty"`
	LastProgressAt     *time.Time `json:"last_progress_at,omitempty"`
	IterationCurrent   int        `json:"iteration_current,omitempty"`
	IterationMax       int        `json:"iteration_max,omitempty"`
	IdleSeconds        int64      `json:"idle_seconds,omitempty"`
	ElapsedSeconds     int64      `json:"elapsed_seconds,omitempty"`
	Status             string     `json:"status"`
	StallState         string     `json:"stall_state,omitempty"`
	StallReason        string     `json:"stall_reason,omitempty"`
}

// RuntimeSummary returns the counts, uptime and version for readers that do not show the health report.
func (o *Observer) RuntimeSummary(ctx context.Context) (RuntimeSummary, error) {
	activeSessions, activeAgents, _, _, err := o.activeSnapshot(ctx)
	if err != nil {
		return RuntimeSummary{}, err
	}
	return RuntimeSummary{
		UptimeSeconds:  o.uptimeSeconds(),
		ActiveSessions: activeSessions,
		ActiveAgents:   activeAgents,
		Version:        o.versionSource().Version,
	}, nil
}

func (o *Observer) uptimeSeconds() int64 {
	return max(int64(o.now().Sub(o.startedAt).Seconds()), 0)
}

// Health returns the current daemon-local observability health snapshot.
func (o *Observer) Health(ctx context.Context) (Health, error) {
	activeSessions, activeAgents, activities, liveIDs, err := o.activeSnapshot(ctx)
	if err != nil {
		return Health{}, err
	}

	globalDBSize, err := globalDatabaseSize(o.registry.Path())
	if err != nil {
		return Health{}, fmt.Errorf("observe: measure global database size: %w", err)
	}

	sessionDBSize, err := o.sessionDBSize.read(ctx, o.homePaths.SessionsDir, o.now())
	if err != nil {
		return Health{}, fmt.Errorf("observe: measure session database size: %w", err)
	}

	executionHealth, err := o.collectLoopExecutionHealthWithLiveSessions(ctx, liveIDs)
	if err != nil {
		return Health{}, fmt.Errorf("observe: collect loop execution health: %w", err)
	}
	schedulerPause, err := o.collectSchedulerPauseHealth(ctx)
	if err != nil {
		return Health{}, fmt.Errorf("observe: collect scheduler pause health: %w", err)
	}
	failureHealth, failureReasons, err := o.collectFailureHealth(ctx)
	if err != nil {
		return Health{}, err
	}
	agentProbes, err := o.collectAgentProbeHealth(ctx)
	if err != nil {
		return Health{}, err
	}
	recentUse, err := o.recentSessionUse(ctx)
	if err != nil {
		return Health{}, err
	}

	retentionHealth := o.retentionHealthSnapshot()
	persistenceHealth := PersistenceHealth{
		Status:             persistenceStatus(retentionHealth),
		GlobalDBSizeBytes:  globalDBSize,
		SessionDBSizeBytes: sessionDBSize,
	}

	reasons := slices.Concat(
		retentionReasons(retentionHealth),
		failureReasons,
		agentProbeReasons(agentProbes, recentUse, o.now().Add(-agentProbeUseWindow)),
	)

	return Health{
		Status:             healthReasonStatus(reasons),
		Reasons:            reasons,
		RecentUse:          recentUse,
		UptimeSeconds:      o.uptimeSeconds(),
		ActiveSessions:     activeSessions,
		ActiveAgents:       activeAgents,
		GlobalDBSizeBytes:  globalDBSize,
		SessionDBSizeBytes: sessionDBSize,
		Persistence:        persistenceHealth,
		Retention:          retentionHealth,
		Failures:           failureHealth,
		AgentProbes:        agentProbes,
		LoopExecutions:     executionHealth,
		SchedulerPause:     schedulerPause,
		Activities:         activities,
		Version:            o.versionSource().Version,
	}, nil
}

func persistenceStatus(retention RetentionHealth) string {
	if retention.LastSweepStatus == retentionSweepStatusError {
		return observeHealthStatusDegraded
	}
	return observeHealthStatusOK
}

func (o *Observer) collectAgentProbeHealth(ctx context.Context) ([]acp.ProbeResult, error) {
	if o.agentProbeSource == nil {
		return nil, nil
	}
	targets, err := o.agentProbeSource(ctx)
	if err != nil {
		return nil, fmt.Errorf("observe: collect agent probe targets: %w", err)
	}
	return acp.ProbeTargets(ctx, targets, acp.ProbeOptions{
		Timeout: o.agentProbeTimeout,
		Now:     o.now,
	}), nil
}

func (o *Observer) activeSnapshot(ctx context.Context) (int, int, []SessionActivityHealth, map[string]struct{}, error) {
	now := o.now()
	if o.sessionSource != nil {
		list := o.sessionSource.List()
		count := 0
		agents := make(map[string]struct{})
		liveIDs := make(map[string]struct{}, len(list))
		var activities []SessionActivityHealth
		for _, info := range list {
			if info == nil || info.State == session.StateStopped || info.State == session.StateOrphaned {
				continue
			}
			count++
			if id := strings.TrimSpace(info.ID); id != "" && isLiveSessionState(string(info.State)) {
				liveIDs[id] = struct{}{}
			}
			if agentName := strings.TrimSpace(info.AgentName); agentName != "" {
				agents[agentName] = struct{}{}
			}
			if activity, ok := sessionActivityHealthFromLiveness(info.ID, info.Liveness, now); ok {
				activities = append(activities, activity)
			}
		}
		return count, len(agents), activities, liveIDs, nil
	}

	sessions, err := o.registry.ListSessions(ctx, store.SessionListQuery{
		ReadScope: store.ReadScope{AllProfiles: true},
	})
	if err != nil {
		return 0, 0, nil, nil, fmt.Errorf("observe: list sessions for health: %w", err)
	}

	count := 0
	agents := make(map[string]struct{})
	liveIDs := make(map[string]struct{})
	var activities []SessionActivityHealth
	for i := range sessions {
		info := &sessions[i]
		if !isLiveSessionState(info.State) {
			continue
		}
		count++
		if id := strings.TrimSpace(info.ID); id != "" {
			liveIDs[id] = struct{}{}
		}
		if agentName := strings.TrimSpace(info.AgentName); agentName != "" {
			agents[agentName] = struct{}{}
		}
		if activity, ok := sessionActivityHealthFromLiveness(info.ID, info.Liveness, now); ok {
			activities = append(activities, activity)
		}
	}

	return count, len(agents), activities, liveIDs, nil
}

func sessionActivityHealthFromLiveness(
	sessionID string,
	liveness *store.SessionLivenessMeta,
	now time.Time,
) (SessionActivityHealth, bool) {
	if liveness == nil || liveness.Activity == nil {
		return SessionActivityHealth{}, false
	}
	activity := store.CloneSessionActivityMeta(liveness.Activity)
	if activity == nil {
		return SessionActivityHealth{}, false
	}
	item := SessionActivityHealth{
		SessionID:          strings.TrimSpace(sessionID),
		TurnID:             activity.TurnID,
		TurnSource:         activity.TurnSource,
		TurnStartedAt:      cloneHealthTime(activity.TurnStartedAt),
		LastActivityAt:     cloneHealthTime(activity.LastActivityAt),
		LastActivityKind:   activity.LastActivityKind,
		LastActivityDetail: activity.LastActivityDetail,
		CurrentTool:        activity.CurrentTool,
		ToolCallID:         activity.ToolCallID,
		LastProgressAt:     cloneHealthTime(activity.LastProgressAt),
		IterationCurrent:   activity.IterationCurrent,
		IterationMax:       activity.IterationMax,
		IdleSeconds:        store.SessionActivityIdleSeconds(activity, now),
		Status:             sessionActivityHealthStatus(liveness, activity),
		StallState:         strings.TrimSpace(liveness.StallState),
		StallReason:        strings.TrimSpace(liveness.StallReason),
	}
	if !now.IsZero() && activity.TurnStartedAt != nil && !activity.TurnStartedAt.IsZero() {
		elapsed := now.UTC().Sub(activity.TurnStartedAt.UTC())
		if elapsed > 0 {
			item.ElapsedSeconds = int64(elapsed.Seconds())
		}
	}
	return item, item.SessionID != ""
}

func sessionActivityHealthStatus(liveness *store.SessionLivenessMeta, activity *store.SessionActivityMeta) string {
	if liveness != nil && strings.TrimSpace(liveness.StallState) != "" {
		return sessionActivityHealthStatusStalled
	}
	if activity != nil {
		switch strings.TrimSpace(activity.LastActivityKind) {
		case healthTimeoutKey:
			return sessionActivityHealthStatusStalled
		case "warning":
			return sessionActivityHealthStatusWarning
		}
	}
	return sessionActivityHealthStatusActive
}

func cloneHealthTime(value *time.Time) *time.Time {
	if value == nil || value.IsZero() {
		return nil
	}
	cloned := value.UTC()
	return &cloned
}
