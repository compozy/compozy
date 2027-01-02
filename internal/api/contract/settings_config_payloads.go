package contract

import (
	"time"

	automationmodel "github.com/compozy/compozy/internal/automation/model"
	"github.com/compozy/compozy/internal/resources"
)

type SettingsBusyInputPayload struct {
	DefaultMode string `json:"default_mode"`
}

type SettingsGeneralConfigPayload struct {
	BusyInput   *SettingsBusyInputPayload  `json:"busy_input,omitzero"`
	Limits      SettingsLimitsPayload      `json:"limits"`
	Permissions SettingsPermissionsPayload `json:"permissions"`
	// SessionTimeout is the deprecated mirror of session.limits.timeout, which no
	// session enforces; IdleReleaseAfter replaces it. Removed in v0.10.0.
	SessionTimeout string `json:"session_timeout"`
	// IdleReleaseAfter mirrors session.supervision.idle_release_after. Omitted on
	// update to keep the current value.
	IdleReleaseAfter        string                  `json:"idle_release_after,omitempty"`
	HTTP                    SettingsHTTPPayload     `json:"http"`
	Daemon                  SettingsDaemonPayload   `json:"daemon"`
	Redact                  SettingsRedactPayload   `json:"redact"`
	Terminal                SettingsTerminalPayload `json:"terminal"`
	ProviderFallbackOnLimit *bool                   `json:"provider_fallback_on_limit,omitzero"`
	ProviderFallbackMinWait *string                 `json:"provider_fallback_min_wait,omitzero"`
	NativeAppsOperatorQuiet *string                 `json:"native_apps_operator_quiet,omitzero"`
	NativeAppsActionTimeout *string                 `json:"native_apps_action_timeout,omitzero"`
	NativeAppsEnabled       *bool                   `json:"native_apps_enabled,omitzero"`
	Browser                 *SettingsBrowserPayload `json:"browser,omitzero"`
	// Desktop mirrors the machine-only [desktop] block. Omitted on update to keep the current value.
	Desktop *SettingsDesktopPayload `json:"desktop,omitzero"`
	// Timezone mirrors defaults.timezone, the user's IANA zone. Omitted on update to keep the
	// current value; "" removes it. Without it, the user zone resolves to an explicit
	// automation.timezone, then the detected host zone, then UTC, and schedules resolve to an
	// explicit automation.timezone, then UTC.
	Timezone *string `json:"timezone,omitempty"`
	// Voice mirrors [session.voice]; omitted on update keeps the current value.
	Voice *SettingsVoicePayload `json:"voice,omitzero"`
}

type SettingsBrowserPayload struct {
	IdleTabTimeout       *string                      `json:"idle_tab_timeout,omitempty"`
	FinishedTabTimeout   *string                      `json:"finished_tab_timeout,omitempty"`
	HumanControlTimeout  *string                      `json:"human_control_timeout,omitempty"`
	DefaultRuntime       string                       `json:"default_runtime"`
	LinkTarget           string                       `json:"link_target"`
	TerminalOpen         bool                         `json:"terminal_open"`
	SearchEngine         string                       `json:"search_engine"`
	CustomSearchURL      string                       `json:"custom_search_url"`
	DefaultViewport      string                       `json:"default_viewport"`
	DefaultZoom          float64                      `json:"default_zoom"`
	DefaultAppearance    string                       `json:"default_appearance"`
	JournalRetentionDays int                          `json:"journal_retention_days"`
	CookieImportEnabled  bool                         `json:"cookie_import_enabled"`
	Remote               SettingsBrowserRemotePayload `json:"remote"`
}

type SettingsBrowserRemotePayload struct {
	Enabled    bool `json:"enabled"`
	MaxFPS     int  `json:"max_fps"`
	MaxQuality int  `json:"max_quality"`
	MaxWidth   int  `json:"max_width"`
}

// SettingsVoicePayload projects [session.voice]. Timeout is a Go duration string.
type SettingsVoicePayload struct {
	Endpoint string `json:"endpoint"`
	Model    string `json:"model"`
	Language string `json:"language"`
	Timeout  string `json:"timeout"`
	MaxBytes int64  `json:"max_bytes"`
}

// SettingsDesktopPayload projects the [desktop] block read by the desktop app.
type SettingsDesktopPayload struct {
	CloseBehavior string `json:"close_behavior,omitempty"`
	EditorCommand string `json:"editor_command"`
}

type SettingsDefaultsPayload struct {
	Agent    string `json:"agent"`
	Provider string `json:"provider,omitempty"`
	// Model and ReasoningEffort refine Provider for sessions that do not pick a
	// runtime; both require Provider. Omitted means the provider's own default.
	Model           string `json:"model,omitempty"`
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
}

type SettingsLimitsPayload struct {
	MaxConcurrentAgents int `json:"max_concurrent_agents"`
}

type SettingsPermissionsPayload struct {
	Mode SettingsPermissionMode `json:"mode"`
}

type SettingsHTTPPayload struct {
	Enabled *bool  `json:"enabled,omitempty"`
	Host    string `json:"host"`
	Port    int    `json:"port"`
}

type SettingsDaemonPayload struct {
	KeepAwake            string `json:"keep_awake,omitempty"`
	Socket               string `json:"socket"`
	MemoryReportInterval string `json:"memory_report_interval"`
	// ReloadTimeouts mirrors the deprecated daemon.reload_timeouts keys, which no code
	// reads. Removed in v0.10.0.
	ReloadTimeouts SettingsDaemonReloadTimeoutsPayload `json:"reload_timeouts"`
}

type SettingsDaemonReloadTimeoutsPayload struct {
	Providers string `json:"providers"`
	MCP       string `json:"mcp"`
}

type SettingsRedactPayload struct {
	Enabled bool `json:"enabled"`
}

type SettingsRolesConfigPayload struct {
	AutoTitle    SettingsRoleConfigPayload      `json:"auto_title"`
	ActionReview *SettingsBackgroundRolePayload `json:"action_review,omitempty"`
	Background   *SettingsBackgroundRolePayload `json:"background,omitempty"`
}

type SettingsBackgroundRolePayload struct {
	Enabled         bool   `json:"enabled"`
	Provider        string `json:"provider"`
	Model           string `json:"model"`
	ReasoningEffort string `json:"reasoning_effort"`
}

type SettingsRoleConfigPayload struct {
	Enabled         bool                          `json:"enabled"`
	Agent           string                        `json:"agent"`
	Provider        string                        `json:"provider"`
	Model           string                        `json:"model"`
	ReasoningEffort string                        `json:"reasoning_effort"`
	Speed           *Speed                        `json:"speed,omitzero"`
	ACPOptions      []AgentACPOptionSelection     `json:"acp_options"`
	FallbackChain   []SettingsRoleFallbackPayload `json:"fallback_chain"`
}

type SettingsRoleFallbackPayload struct {
	SessionEnv      map[string]SessionEnvBindingPayload `json:"session_env,omitempty"`
	Provider        string                              `json:"provider"`
	Model           string                              `json:"model"`
	ReasoningEffort string                              `json:"reasoning_effort"`
	Speed           *Speed                              `json:"speed,omitzero"`
	ACPOptions      []AgentACPOptionSelection           `json:"acp_options"`
	// Command is the route account; always present on the settings surface, empty inherits.
	Command string `json:"command"`
}

type SettingsExtensionTrustPayload struct {
	AllowUnverified bool `json:"allow_unverified"`
}

type SettingsExtensionSourcesPayload struct {
	GitHub SettingsExtensionGitHubSourcePayload `json:"github"`
	Git    SettingsExtensionGitSourcePayload    `json:"git"`
}

type SettingsExtensionGitHubSourcePayload struct {
	Enabled bool   `json:"enabled"`
	BaseURL string `json:"base_url"`
}

type SettingsExtensionGitSourcePayload struct {
	Enabled bool `json:"enabled"`
}

type SettingsExtensionDevPayload struct {
	WatchInterval string `json:"watch_interval"`
}

type SettingsSkillsConfigPayload struct {
	Enabled                 bool     `json:"enabled"`
	Sources                 []string `json:"sources"`
	CustomSources           []string `json:"custom_sources"`
	DisabledSkills          []string `json:"disabled_skills,omitempty"`
	PollInterval            string   `json:"poll_interval"`
	AllowedMarketplaceHooks []string `json:"allowed_marketplace_hooks,omitempty"`
}

type SettingsAutomationConfigPayload struct {
	Enabled bool `json:"enabled"`
	// Timezone is the effective schedule zone. On update, an unchanged value keeps an inherited
	// zone inherited; a different value becomes the automation.timezone override.
	Timezone string `json:"timezone"`
	// TimezoneInherited reports that automation.timezone is unset and follows defaults.timezone.
	// On update, true removes the override.
	TimezoneInherited         bool                            `json:"timezone_inherited,omitempty"`
	PrechecksEnabled          *bool                           `json:"prechecks_enabled,omitzero"`
	PrechecksTimeout          *string                         `json:"prechecks_timeout,omitzero"`
	PrechecksMaxConcurrent    *int                            `json:"prechecks_max_concurrent,omitzero"`
	PrechecksMinInterval      *string                         `json:"prechecks_min_interval,omitzero"`
	PrechecksFailureThreshold *int                            `json:"prechecks_failure_threshold,omitzero"`
	MaxConcurrentJobs         int                             `json:"max_concurrent_jobs"`
	DefaultFireLimit          automationmodel.FireLimitConfig `json:"default_fire_limit"`
}

type SettingsObservabilityConfigPayload struct {
	Enabled        bool                                   `json:"enabled"`
	RetentionDays  int                                    `json:"retention_days"`
	MaxGlobalBytes int64                                  `json:"max_global_bytes"`
	Transcripts    SettingsObservabilityTranscriptPayload `json:"transcripts"`
}

type SettingsObservabilityTranscriptPayload struct {
	Enabled            bool  `json:"enabled"`
	SegmentBytes       int   `json:"segment_bytes"`
	MaxBytesPerSession int64 `json:"max_bytes_per_session"`
}

type SettingsExtensionsConfigPayload struct {
	Trust     SettingsExtensionTrustPayload     `json:"trust"`
	Sources   SettingsExtensionSourcesPayload   `json:"sources"`
	Dev       SettingsExtensionDevPayload       `json:"dev"`
	Resources SettingsExtensionResourcesPayload `json:"resources"`
}

type SettingsExtensionResourcesPayload struct {
	AllowedKinds           []string                          `json:"allowed_kinds,omitempty"`
	MaxScope               resources.ResourceScopeKind       `json:"max_scope,omitempty"`
	SnapshotRateLimit      SettingsExtensionRateLimitPayload `json:"snapshot_rate_limit"`
	OperatorWriteRateLimit SettingsExtensionRateLimitPayload `json:"operator_write_rate_limit"`
}

type SettingsExtensionRateLimitPayload struct {
	Requests int    `json:"requests"`
	Window   string `json:"window"`
	Queue    int    `json:"queue"`
}

type SettingsConfigPathsPayload struct {
	HomeDir          string `json:"home_dir"`
	GlobalConfig     string `json:"global_config"`
	GlobalMCPSidecar string `json:"global_mcp_sidecar"`
	LogFile          string `json:"log_file"`
	DaemonInfo       string `json:"daemon_info"`
}

type SettingsDaemonRuntimePayload struct {
	Available      bool       `json:"available"`
	Status         string     `json:"status,omitempty"`
	PID            int        `json:"pid,omitzero"`
	StartedAt      *time.Time `json:"started_at,omitempty"`
	UptimeSeconds  int64      `json:"uptime_seconds"`
	Socket         string     `json:"socket,omitempty"`
	HTTPHost       string     `json:"http_host,omitempty"`
	HTTPPort       int        `json:"http_port,omitzero"`
	ActiveSessions int        `json:"active_sessions"`
	ActiveAgents   int        `json:"active_agents"`
	TotalSessions  int        `json:"total_sessions"`
	Version        string     `json:"version,omitempty"`
	HostTimezone   string     `json:"host_timezone,omitempty"`
	// FallbackTimezone is the zone agents use while defaults.timezone is unset: an explicit
	// automation.timezone, else the host zone, else UTC. FallbackTimezoneSource is automation,
	// host, or utc.
	FallbackTimezone       string `json:"fallback_timezone,omitempty"`
	FallbackTimezoneSource string `json:"fallback_timezone_source,omitempty"`
}

type SettingsAutomationRuntimePayload struct {
	HostTimezone string `json:"host_timezone,omitempty"`
	// InheritedTimezone is the schedule zone used while automation.timezone is unset.
	InheritedTimezone string     `json:"inherited_timezone,omitempty"`
	Available         bool       `json:"available"`
	Running           bool       `json:"running"`
	SchedulerRunning  bool       `json:"scheduler_running"`
	JobTotal          int        `json:"job_total"`
	JobEnabled        int        `json:"job_enabled"`
	TriggerTotal      int        `json:"trigger_total"`
	TriggerEnabled    int        `json:"trigger_enabled"`
	NextFire          *time.Time `json:"next_fire,omitempty"`
	LastSyncedAt      *time.Time `json:"last_synced_at,omitempty"`
}

type SettingsObservabilityRuntimePayload struct {
	Available          bool   `json:"available"`
	Status             string `json:"status,omitempty"`
	GlobalDBSizeBytes  int64  `json:"global_db_size_bytes"`
	SessionDBSizeBytes int64  `json:"session_db_size_bytes"`
	ActiveSessions     int    `json:"active_sessions"`
	ActiveAgents       int    `json:"active_agents"`
	UptimeSeconds      int64  `json:"uptime_seconds"`
}

// SettingsLogTailEventPayload is the shared SSE payload for daemon log tailing.
type SettingsLogTailEventPayload struct {
	Line string `json:"line"`
}

type SettingsLogTailCapabilityPayload struct {
	Available bool                    `json:"available"`
	StreamURL string                  `json:"stream_url,omitempty"`
	Transport SettingsStreamTransport `json:"transport,omitempty"`
}

type SettingsActionMetadataPayload struct {
	Name      string                   `json:"name"`
	Available bool                     `json:"available"`
	Behavior  SettingsMutationBehavior `json:"behavior"`
}

type SettingsGeneralActionsPayload struct {
	Restart SettingsActionMetadataPayload `json:"restart"`
}

type SettingsOperationalLinkPayload struct {
	Label string `json:"label"`
	Path  string `json:"path"`
}

type SettingsTransportParityPayload struct {
	Known          bool `json:"known"`
	SettingsHTTP   bool `json:"settings_http"`
	SettingsUDS    bool `json:"settings_uds"`
	ExtensionsHTTP bool `json:"extensions_http"`
	ExtensionsUDS  bool `json:"extensions_uds"`
}

type SettingsInstalledExtensionPayload struct {
	Name          string                                    `json:"name"`
	Version       string                                    `json:"version,omitempty"`
	Enabled       bool                                      `json:"enabled"`
	State         string                                    `json:"state,omitempty"`
	Health        string                                    `json:"health,omitempty"`
	HealthMessage string                                    `json:"health_message,omitempty"`
	LastError     string                                    `json:"last_error,omitempty"`
	RequiresEnv   []string                                  `json:"requires_env,omitempty"`
	MissingEnv    []string                                  `json:"missing_env,omitempty"`
	Palette       *SettingsInstalledExtensionPalettePayload `json:"palette,omitzero"`
}

type SettingsInstalledExtensionPalettePayload struct {
	Commands []SettingsInstalledExtensionPaletteCommandPayload `json:"commands"`
	Views    []SettingsInstalledExtensionPaletteViewPayload    `json:"views"`
}

type SettingsInstalledExtensionPaletteCommandPayload struct {
	ID             string   `json:"id"`
	Title          string   `json:"title"`
	Bindings       []string `json:"bindings"`
	DefaultBinding string   `json:"default_binding,omitempty"`
	DefaultDormant bool     `json:"default_dormant"`
	ConflictWith   string   `json:"conflict_with,omitempty"`
	Available      bool     `json:"available"`
	Reason         string   `json:"reason,omitempty"`
}

type SettingsInstalledExtensionPaletteViewPayload struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
}
