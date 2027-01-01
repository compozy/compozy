package config

import (
	"fmt"

	"time"

	"github.com/compozy/compozy/internal/resources"
)

const (
	mergeReadKey = "read"
)

const providersConfigKey = "providers"

// FileError preserves the source file for configuration read/decode failures.
type FileError struct {
	Op   string
	Path string
	Err  error
}

func (e FileError) Error() string {
	return fmt.Sprintf("%s config file %q: %v", e.Op, e.Path, e.Err)
}

func (e FileError) Unwrap() error {
	return e.Err
}

type httpOverlay struct {
	Enabled *bool   `toml:"enabled"`
	Host    *string `toml:"host"`
	Port    *int    `toml:"port"`
}

type defaultsOverlay struct {
	Agent           *string `toml:"agent"`
	Provider        *string `toml:"provider"`
	Model           *string `toml:"model"`
	ReasoningEffort *string `toml:"reasoning_effort"`
	Timezone        *string `toml:"timezone"`
}

type agentsOverlay struct {
	AlwaysOn  AlwaysOnOverlay                 `toml:"always_on"`
	Soul      soulOverlay                     `toml:"soul"`
	Heartbeat heartbeatOverlay                `toml:"heartbeat"`
	Overrides map[string]agentOverrideOverlay `toml:"overrides"`
}

type soulOverlay struct {
	Enabled                *bool  `toml:"enabled"`
	MaxBodyBytes           *int64 `toml:"max_body_bytes"`
	ContextProjectionBytes *int64 `toml:"context_projection_bytes"`
}

type heartbeatOverlay struct {
	Sources                      heartbeatSourcesOverlay `toml:"sources"`
	TriageProvider               *string                 `toml:"triage_provider"`
	TriageModels                 map[string]string       `toml:"triage_models"`
	MaxInterval                  *time.Duration          `toml:"max_interval"`
	MaxConcurrentTriage          *int                    `toml:"max_concurrent_triage"`
	QuietBackoffCap              *time.Duration          `toml:"quiet_backoff_cap"`
	FatigueLimit                 *int                    `toml:"fatigue_limit"`
	Enabled                      *bool                   `toml:"enabled"`
	MaxBodyBytes                 *int64                  `toml:"max_body_bytes"`
	ContextProjectionBytes       *int64                  `toml:"context_projection_bytes"`
	MinInterval                  *time.Duration          `toml:"min_interval"`
	DefaultInterval              *time.Duration          `toml:"default_interval"`
	WakeCooldown                 *time.Duration          `toml:"wake_cooldown"`
	MaxWakesPerCycle             *int                    `toml:"max_wakes_per_cycle"`
	ActiveSessionOnly            *bool                   `toml:"active_session_only"`
	AllowActiveHoursPreferences  *bool                   `toml:"allow_active_hours_preferences"`
	WakeEventRetention           *time.Duration          `toml:"wake_event_retention"`
	SessionHealthStaleAfter      *time.Duration          `toml:"session_health_stale_after"`
	SessionHealthHookMinInterval *time.Duration          `toml:"session_health_hook_min_interval"`
}

type limitsOverlay struct {
	MaxConcurrentAgents *int `toml:"max_concurrent_agents"`
}

type sessionOverlay struct {
	ComponentCatalog *bool                          `toml:"component_catalog"`
	Restart          sessionRestartOverlay          `toml:"restart"`
	ProviderFallback sessionProviderFallbackOverlay `toml:"provider_fallback"`
	AuthRecovery     sessionAuthRecoveryOverlay     `toml:"auth_recovery"`
	Stop             sessionStopOverlay             `toml:"stop"`
	Limits           sessionLimitsOverlay           `toml:"limits"`
	Supervision      sessionSupervisionOverlay      `toml:"supervision"`
	BusyInput        sessionBusyInputOverlay        `toml:"busy_input"`
	Messaging        sessionMessagingOverlay        `toml:"messaging"`
	Attachments      sessionAttachmentsOverlay      `toml:"attachments"`
	Checkpoints      sessionCheckpointsOverlay      `toml:"checkpoints"`
	Move             sessionMoveOverlay             `toml:"move"`
	Derive           sessionDeriveOverlay           `toml:"derive"`
	Spawn            sessionSpawnOverlay            `toml:"spawn"`
	Voice            sessionVoiceOverlay            `toml:"voice"`
}

type sessionStopOverlay struct {
	CooperativeGrace *time.Duration `toml:"cooperative_grace"`
}

type sessionLimitsOverlay struct {
	Timeout *time.Duration `toml:"timeout"`
}

type sessionSupervisionOverlay struct {
	QuietAfter *time.Duration `toml:"quiet_after"`
	StopGrace  *time.Duration `toml:"stop_grace"`
	// IdleReleaseAfter is independent of the quiet watchdog keys.
	IdleReleaseAfter *time.Duration `toml:"idle_release_after"`
	// Always translate released keys when loading a saved configuration.
	ActivityHeartbeatInterval *time.Duration `toml:"activity_heartbeat_interval"`
	ProgressNotifyInterval    *time.Duration `toml:"progress_notify_interval"`
	PromptDeadline            *time.Duration `toml:"prompt_deadline"`
	InactivityWarningAfter    *time.Duration `toml:"inactivity_warning_after"`
	InactivityTimeout         *time.Duration `toml:"inactivity_timeout"`
	TimeoutCancelGrace        *time.Duration `toml:"timeout_cancel_grace"`
}

type sessionBusyInputOverlay struct {
	SteerBoundaryTimeout *time.Duration `toml:"steer_boundary_timeout"`
	DefaultMode          *string        `toml:"default_mode"`
	QueueCap             *int           `toml:"queue_cap"`
	MaxTextBytes         *int           `toml:"max_text_bytes"`
}

type permissionsOverlay struct {
	Mode *PermissionMode `toml:"mode"`
}

type providerOverlay struct {
	AutoCompactWindow   *int                        `toml:"auto_compact_window"`
	ReviewerMode        *string                     `toml:"reviewer_mode"`
	Command             *string                     `toml:"command"`
	SessionEnv          SessionEnv                  `toml:"session_env"`
	SteerCapability     *SteerCapability            `toml:"steer_capability"`
	DisplayName         *string                     `toml:"display_name"`
	Models              *providerModelsOverlay      `toml:"models"`
	Harness             *ProviderHarness            `toml:"harness"`
	RuntimeProvider     *string                     `toml:"runtime_provider"`
	Transport           *string                     `toml:"transport"`
	BaseURL             *string                     `toml:"base_url"`
	AuthMode            *ProviderAuthMode           `toml:"auth_mode"`
	EnvPolicy           *ProviderEnvPolicy          `toml:"env_policy"`
	RuntimeMCP          *string                     `toml:"runtime_mcp"`
	HomePolicy          *ProviderHomePolicy         `toml:"home_policy"`
	NoneSecurity        *ProviderNoneSecurity       `toml:"none_security"`
	AuthStatusCmd       *string                     `toml:"auth_status_command"`
	AuthLoginCmd        *string                     `toml:"auth_login_command"`
	AuthACPMethod       *string                     `toml:"auth_acp_method"`
	SessionMCP          *bool                       `toml:"session_mcp"`
	Enabled             *bool                       `toml:"enabled"`
	SessionMCPTransport *MCPServerTransport         `toml:"session_mcp_transport"`
	CredentialSlots     []providerCredentialOverlay `toml:"credential_slots"`
	MCPServers          []mcpServerOverlay          `toml:"mcp_servers"`
}

type providerModelsOverlay struct {
	Default   *string                        `toml:"default"`
	Curated   []ProviderModelConfig          `toml:"curated"`
	Discovery providerModelsDiscoveryOverlay `toml:"discovery"`
	Reasoning providerReasoningOverlay       `toml:"reasoning"`
}

type modelCatalogOverlay struct {
	Sources modelCatalogSourcesOverlay `toml:"sources"`
}

type modelCatalogSourcesOverlay struct {
	ModelsDev modelsDevSourceOverlay `toml:"models_dev"`
}

type modelsDevSourceOverlay struct {
	Enabled  *bool   `toml:"enabled"`
	Endpoint *string `toml:"endpoint"`
	TTL      *string `toml:"ttl"`
	Timeout  *string `toml:"timeout"`
}

type providerCredentialOverlay struct {
	Name      *string `toml:"name"`
	TargetEnv *string `toml:"target_env"`
	SecretRef *string `toml:"secret_ref"`
	Kind      *string `toml:"kind"`
	Required  *bool   `toml:"required"`
}

type observabilityOverlay struct {
	Enabled           *bool                           `toml:"enabled"`
	RetentionDays     *int                            `toml:"retention_days"`
	MaxGlobalBytes    *int64                          `toml:"max_global_bytes"`
	AgentProbeTimeout *time.Duration                  `toml:"agent_probe_timeout"`
	Transcripts       observabilityTranscriptsOverlay `toml:"transcripts"`
	Slow              *observabilitySlowOverlay       `toml:"slow"`
	Capture           *captureOverlay                 `toml:"capture"`
	OTel              *observabilityOTelOverlay       `toml:"otel"`
	Pyroscope         *observabilityPyroscopeOverlay  `toml:"pyroscope"`
}

type observabilityTranscriptsOverlay struct {
	Enabled            *bool  `toml:"enabled"`
	SegmentBytes       *int   `toml:"segment_bytes"`
	MaxBytesPerSession *int64 `toml:"max_bytes_per_session"`
}

type skillsOverlay struct {
	Enabled                 *bool          `toml:"enabled"`
	Sources                 *[]string      `toml:"sources"`
	CustomSources           *[]string      `toml:"custom_sources"`
	DisabledSkills          *[]string      `toml:"disabled_skills"`
	PollInterval            *time.Duration `toml:"poll_interval"`
	AllowedMarketplaceHooks *[]string      `toml:"allowed_marketplace_hooks"`
}

type extensionsOverlay struct {
	Trust     extensionsTrustOverlay     `toml:"trust"`
	Sources   extensionsSourcesOverlay   `toml:"sources"`
	Dev       extensionsDevOverlay       `toml:"dev"`
	Resources extensionsResourcesOverlay `toml:"resources"`
}

type extensionsResourcesOverlay struct {
	AllowedKinds           *[]resources.ResourceKind    `toml:"allowed_kinds"`
	MaxScope               *resources.ResourceScopeKind `toml:"max_scope"`
	SnapshotRateLimit      extensionsRateLimitOverlay   `toml:"snapshot_rate_limit"`
	OperatorWriteRateLimit extensionsRateLimitOverlay   `toml:"operator_write_rate_limit"`
}

type extensionsRateLimitOverlay struct {
	Requests *int           `toml:"requests"`
	Window   *time.Duration `toml:"window"`
	Queue    *int           `toml:"queue"`
}

type hooksOverlay struct {
	Declarations []parsedHookDeclaration `toml:"declarations"`
}

type mcpAuthOverlay struct {
	Registration    *MCPAuthRegistration `toml:"registration"`
	IssuerURL       *string              `toml:"issuer_url"`
	ClientID        *string              `toml:"client_id"`
	ClientSecretRef *string              `toml:"client_secret_ref"`
	Scopes          *[]string            `toml:"scopes"`
}

func applyOptional[T any](source *T, target *T) {
	if source != nil {
		*target = *source
	}
}
