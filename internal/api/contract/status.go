package contract

import "time"

const (
	// StatusSchemaVersion identifies the public status/doctor payload contract.
	StatusSchemaVersion = "2026-10-07"
)

// SchemaStreamStatus reports one daemon-global migration stream's applied state.
type SchemaStreamStatus struct {
	Stream       string `json:"stream"`
	Version      int64  `json:"version"`
	AppliedCount int    `json:"applied_count"`
	SumDigest    string `json:"sum_digest"`
}

// DaemonReadinessPhase is the daemon lifecycle phase reported beside `status`.
type DaemonReadinessPhase string

const (
	// DaemonReadinessStarting means boot steps are still running before the daemon serves reads.
	DaemonReadinessStarting DaemonReadinessPhase = "starting"
	// DaemonReadinessServing means the read model is served while session recovery still runs.
	DaemonReadinessServing DaemonReadinessPhase = "serving"
	// DaemonReadinessReady means recovery finished; `status` is `running` unless the daemon drains.
	DaemonReadinessReady DaemonReadinessPhase = "ready"
	// DaemonReadinessStopping means shutdown has begun.
	DaemonReadinessStopping DaemonReadinessPhase = "stopping"
)

// DaemonReadinessPayload reports the lifecycle phase and the step currently running in it.
// It is additive: `status: running` still means fully ready.
type DaemonReadinessPayload struct {
	Phase DaemonReadinessPhase `json:"phase"`
	Step  string               `json:"step,omitempty"`
	Since time.Time            `json:"since"`
}

// DaemonStatusPayload is the shared daemon status response payload.
type DaemonStatusPayload struct {
	KeepAwakeActive *bool                `json:"keep_awake_active,omitempty"`
	Status          string               `json:"status"`
	PID             int                  `json:"pid"`
	StartedAt       time.Time            `json:"started_at"`
	Socket          string               `json:"socket"`
	HTTPHost        string               `json:"http_host"`
	HTTPPort        int                  `json:"http_port"`
	UserHomeDir     string               `json:"user_home_dir"`
	OS              string               `json:"os,omitempty"`
	ActiveSessions  int                  `json:"active_sessions"`
	TotalSessions   int                  `json:"total_sessions"`
	Version         string               `json:"version,omitempty"`
	MinAppVersion   string               `json:"min_app_version"`
	SchemaStreams   []SchemaStreamStatus `json:"schema_streams"`
	// Readiness is absent from daemons that predate lifecycle phases.
	Readiness *DaemonReadinessPayload `json:"readiness,omitzero"`
	// RuntimeRestart is present when the daemon no longer runs the installed executable.
	RuntimeRestart *RuntimeRestartPayload `json:"runtime_restart,omitzero"`
}

type RuntimeRestartPayload struct {
	InstalledVersion     string `json:"installed_version,omitempty"`
	ReplacementAvailable bool   `json:"replacement_available"`
}

// StatusPayload is the hard-cut runtime status surface shared by HTTP, UDS, and CLI JSON.
type StatusPayload struct {
	SchemaVersion    string                           `json:"schema_version"`
	GeneratedAt      time.Time                        `json:"generated_at"`
	Daemon           DaemonStatusPayload              `json:"daemon"`
	Sessions         SessionAggregatePayload          `json:"sessions"`
	SubprocessHealth SubprocessHealthAggregatePayload `json:"subprocess_health"`
	Health           ObserveHealthPayload             `json:"health"`
	Automation       AutomationHealthPayload          `json:"automation"`
	LoopExecutions   LoopExecutionHealthPayload       `json:"loop_executions"`
	SchedulerPause   SchedulerPauseHealthPayload      `json:"scheduler_pause"`
	Providers        []ProviderStatusPayload          `json:"providers,omitempty"`
	MCPServers       []MCPServerStatusPayload         `json:"mcp_servers,omitempty"`
	Skills           SkillRuntimeStatusPayload        `json:"skills"`
	Config           ConfigRuntimeStatusPayload       `json:"config"`
	LogTail          LogTailStatusPayload             `json:"log_tail"`
	// OTel is absent only from daemons that predate OTLP export; clients treat it as unknown.
	OTel *OTelStatusPayload `json:"otel,omitzero"`
}

// OTelStatusPayload reports OTLP export state, target, and per-signal health.
type OTelStatusPayload struct {
	// State is disabled, inactive_observability_disabled, ok, or degraded.
	State              string                  `json:"state"`
	Protocol           string                  `json:"protocol,omitempty"`
	EndpointHost       string                  `json:"endpoint_host,omitempty"`
	SampleRatio        float64                 `json:"sample_ratio"`
	ForwardToProviders bool                    `json:"forward_to_providers"`
	Traces             OTelSignalStatusPayload `json:"traces"`
	Metrics            OTelSignalStatusPayload `json:"metrics"`
	DroppedSpans       int64                   `json:"dropped_spans"`
}

// OTelSignalStatusPayload reports one exported signal's health.
type OTelSignalStatusPayload struct {
	Enabled      bool      `json:"enabled"`
	LastExportAt time.Time `json:"last_export_at,omitzero"`
	// LastErrorClass is the fixed class of the last export failure; absent when the last export succeeded.
	LastErrorClass string `json:"last_error_class,omitempty"`
	FailedExports  int64  `json:"failed_exports"`
}

// DoctorPayload is the diagnostic probe result shared by HTTP, UDS, and CLI JSON.
type DoctorPayload struct {
	SchemaVersion string               `json:"schema_version"`
	GeneratedAt   time.Time            `json:"generated_at"`
	DurationMS    int64                `json:"duration_ms"`
	Status        string               `json:"status"`
	Summary       DoctorSummaryPayload `json:"summary"`
	Items         []DiagnosticItem     `json:"items"`
}

// DoctorSummaryPayload provides stable severity counters for agents.
type DoctorSummaryPayload struct {
	Total            int            `json:"total"`
	CountsBySeverity map[string]int `json:"counts_by_severity"`
}

// ProviderStatusPayload reports one provider's auth readiness in the status surface.
type ProviderStatusPayload struct {
	Name        string `json:"name"`
	DisplayName string `json:"display_name,omitempty"`
	Default     bool   `json:"default"`
	// Enabled is false when the user switched the provider off.
	Enabled bool `json:"enabled"`
	// InUse is true for the default provider, the provider of an agent or role, and each provider that a
	// session used in the last 30 days.
	InUse bool `json:"in_use"`
	// Unverified is true when no live check confirmed the reported state.
	Unverified    bool                           `json:"unverified"`
	Mode          string                         `json:"mode,omitempty"`
	EnvPolicy     string                         `json:"env_policy,omitempty"`
	HomePolicy    string                         `json:"home_policy,omitempty"`
	State         string                         `json:"state"`
	Code          string                         `json:"code,omitempty"`
	Message       string                         `json:"message,omitempty"`
	StatusCommand string                         `json:"status_command,omitempty"`
	Login         ProviderLoginDescriptorPayload `json:"login"`
	LastProbeAt   *time.Time                     `json:"last_probe_at,omitempty"`
}

// MCPServerStatusPayload reports configured MCP server availability.
type MCPServerStatusPayload struct {
	Name          string `json:"name"`
	Scope         string `json:"scope"`
	WorkspaceID   string `json:"workspace_id,omitempty"`
	AuthStatus    string `json:"auth_status,omitempty"`
	Configured    bool   `json:"configured"`
	Initialized   bool   `json:"initialized"`
	State         string `json:"state"`
	Probe         string `json:"probe,omitempty"`
	ToolCount     int    `json:"tool_count,omitzero"`
	Reason        string `json:"reason,omitempty"`
	Diagnostic    string `json:"diagnostic,omitempty"`
	Transport     string `json:"transport,omitempty"`
	RuntimeStatus string `json:"runtime_status"`
}

// SkillRuntimeStatusPayload summarizes the skill registry's availability.
type SkillRuntimeStatusPayload struct {
	RuntimeAvailable bool                     `json:"runtime_available"`
	DiscoveredCount  int                      `json:"discovered_count"`
	DisabledCount    int                      `json:"disabled_count"`
	Diagnostics      []SkillDiagnosticPayload `json:"diagnostics,omitempty"`
}

// ConfigRuntimeStatusPayload reports daemon config validation and apply lifecycle state.
type ConfigRuntimeStatusPayload struct {
	Status          string                         `json:"status"`
	Validated       bool                           `json:"validated"`
	ValidationError string                         `json:"validation_error,omitempty"`
	HomeDir         string                         `json:"home_dir,omitempty"`
	ConfigFile      string                         `json:"config_file,omitempty"`
	RestartRequired bool                           `json:"restart_required"`
	ApplyState      string                         `json:"apply_state"`
	Diagnostics     []ConfigLayerDiagnosticPayload `json:"diagnostics,omitempty"`
}

// ConfigLayerDiagnosticPayload reports a dormant profile config artifact, or an authored source that
// does not load and that the daemon holds back.
type ConfigLayerDiagnosticPayload struct {
	Code    string `json:"code"`
	Layer   string `json:"layer"`
	Profile string `json:"profile"`
	Path    string `json:"path"`
	Message string `json:"message"`
}

// LogTailStatusPayload reports the log-tail capability advertised by settings.
type LogTailStatusPayload struct {
	Available bool   `json:"available"`
	Status    string `json:"status"`
}

// SessionAggregatePayload summarizes current session state.
type SessionAggregatePayload struct {
	Active   int            `json:"active"`
	Total    int            `json:"total"`
	ByStatus map[string]int `json:"by_status,omitempty"`
	ByBadge  map[string]int `json:"by_badge,omitempty"`
}

// SubprocessHealthAggregatePayload summarizes active ACP subprocess health.
type SubprocessHealthAggregatePayload struct {
	Status    string                           `json:"status"`
	Monitored int                              `json:"monitored"`
	Healthy   int                              `json:"healthy"`
	Unhealthy int                              `json:"unhealthy"`
	Sessions  []SubprocessHealthSessionPayload `json:"sessions,omitempty"`
}

// SubprocessHealthSessionPayload identifies one active session with a failed verdict.
type SubprocessHealthSessionPayload struct {
	SessionID           string     `json:"session_id"`
	WorkspaceID         string     `json:"workspace_id"`
	AgentName           string     `json:"agent_name"`
	ConsecutiveFailures int        `json:"consecutive_failures"`
	LastCheckedAt       *time.Time `json:"last_checked_at,omitempty"`
	Reason              string     `json:"reason,omitempty"`
}

// LoopExecutionHealthPayload exposes observer-owned Loop execution health in the status surface.
type LoopExecutionHealthPayload struct {
	Status                 string                      `json:"status"`
	QueueDepthTotal        int                         `json:"queue_depth_total"`
	OldestQueuedAt         *time.Time                  `json:"oldest_queued_at,omitempty"`
	OldestQueueAgeMilli    int64                       `json:"oldest_queue_age_ms"`
	ActiveExecutions       int                         `json:"active_executions"`
	ActiveOrphanExecutions int                         `json:"active_orphan_executions"`
	StuckExecutions        []StuckLoopExecutionPayload `json:"stuck_executions,omitempty"`
	ByStatus               map[string]int              `json:"by_status,omitempty"`
}

// StuckLoopExecutionPayload reports one open Loop execution that exceeded its stuck threshold.
type StuckLoopExecutionPayload struct {
	ExecutionID string `json:"execution_id"`
	LoopRunID   string `json:"loop_run_id"`
	Kind        string `json:"kind"`
	NodeID      string `json:"node_id,omitempty"`
	Status      string `json:"status"`
	OriginKind  string `json:"origin_kind,omitempty"`
	SessionID   string `json:"session_id,omitempty"`
	AgeMillis   int64  `json:"age_ms"`
}

// SchedulerPauseHealthPayload exposes the daemon scheduler pause singleton state.
type SchedulerPauseHealthPayload struct {
	Paused    bool       `json:"paused"`
	PausedBy  string     `json:"paused_by,omitempty"`
	PausedAt  *time.Time `json:"paused_at,omitempty"`
	Reason    string     `json:"reason,omitempty"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
}
