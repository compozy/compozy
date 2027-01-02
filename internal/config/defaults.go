package config

import (
	"time"

	automationpkg "github.com/compozy/compozy/internal/automation/model"
)

// DefaultMCPClientMetadataURL is the public OAuth client identity used by MCP authorization.
const DefaultMCPClientMetadataURL = "https://compozy.com/.well-known/mcp-client.json"

// DefaultWithHome returns the built-in default configuration for the supplied Compozy home.
func defaultSessionConfig() SessionConfig {
	return SessionConfig{
		ComponentCatalog: true,
		Restart:          DefaultSessionRestartConfig(),
		ProviderFallback: SessionProviderFallbackConfig{OnLimit: true, MinWait: 15 * time.Minute},
		AuthRecovery:     DefaultSessionAuthRecoveryConfig(),
		Stop:             DefaultSessionStopConfig(),
		Limits:           SessionLimitsConfig{},
		Supervision:      DefaultSessionSupervisionConfig(),
		BusyInput:        DefaultSessionBusyInputConfig(),
		Messaging:        DefaultSessionMessagingConfig(),
		Derive:           DefaultSessionDeriveConfig(),
		Spawn:            DefaultSessionSpawnConfig(),
		Move:             DefaultSessionMoveConfig(),
		Checkpoints:      DefaultSessionCheckpointsConfig(),
		Attachments:      DefaultSessionAttachmentsConfig(),
		Voice:            DefaultSessionVoiceConfig(),
	}
}

func DefaultWithHome(homePaths HomePaths) Config {
	return Config{
		Cases:            CasesConfig{Retention: 8760 * time.Hour},
		ProviderProxy:    DefaultProviderProxyConfig(),
		ProviderUsage:    DefaultProviderUsageConfig(),
		ProviderAdapters: DefaultProviderAdaptersConfig(),
		Credentials:      CredentialsConfig{RequestTTL: "24h", MaxGrant: "8h"},
		Vault:            VaultConfig{KeyProvider: VaultKeyProviderFile},
		Daemon:           defaultDaemonConfig(homePaths),
		Desktop:          DesktopConfig{CloseBehavior: "quit"},
		HTTP:             HTTPConfig{Host: "localhost", Port: 2123},
		App:              defaultAppConfig(),
		WindowManager:    DefaultWindowManagerConfig(),
		NativeApps:       NativeAppsConfig{OperatorQuiet: 3 * time.Second, ActionTimeout: 30 * time.Second},
		Browser:          DefaultBrowserConfig(),
		Terminal:         DefaultTerminalConfig(),
		CmdPalette:       DefaultCmdPaletteConfig(),
		UserScope:        UserScopeConfig{WorkDir: "~"},
		Defaults: DefaultsConfig{
			Agent: DefaultAgentName,
		},
		Agents: AgentsConfig{
			AlwaysOn:  DefaultAlwaysOnConfig(),
			Soul:      DefaultSoulConfig(),
			Heartbeat: DefaultHeartbeatConfig(),
		},
		Session: defaultSessionConfig(),
		Permissions: PermissionsConfig{
			Mode: PermissionModeApproveAll,
		},
		MCP: MCPConfig{
			OAuth: MCPOAuthConfig{
				ClientMetadataURL: DefaultMCPClientMetadataURL,
				RedirectURI:       "http://127.0.0.1:2123/api/mcp/oauth/callback",
			},
			Stdio:              DefaultMCPStdioConfig(),
			StatusProbeTimeout: DefaultMCPStatusProbeTimeout,
			ToolCallTimeout:    DefaultMCPToolCallTimeout,
		},
		Providers:     map[string]ProviderConfig{},
		ModelCatalog:  DefaultModelCatalogConfig(),
		Marketplace:   DefaultMarketplaceRuntimeConfig(),
		Observability: defaultObservabilityConfig(),
		Log:           defaultLogConfig(),
		Redact:        RedactConfig{Enabled: true},
		Shell:         DefaultShellConfig(),
		Attention:     DefaultAttentionConfig(),
		Subagents:     DefaultSubagentsConfig(),
		Roles:         DefaultRolesConfig(),
		RoleSources:   defaultRoleFieldSources(),
		Skills: SkillsConfig{
			Enabled:       true,
			Sources:       []string{SkillSourceAgents},
			CustomSources: []string{},
			PollInterval:  defaultSkillsPollInterval,
		},
		Extensions: defaultExtensionsConfig(),
		Tools:      DefaultToolsConfig(),
		Automation: AutomationConfig{
			Enabled:           true,
			Prechecks:         DefaultAutomationPrechecks(),
			MaxConcurrentJobs: automationpkg.DefaultMaxConcurrentJobs,
			DefaultFireLimit:  automationpkg.DefaultFireLimitConfig(),
			Suggestions: AutomationSuggestionsConfig{
				PendingCap: automationpkg.DefaultSuggestionPendingCap,
			},
		},
		Loops:     DefaultLoopsConfig(),
		Goals:     DefaultGoalsConfig(),
		Computers: DefaultComputersConfig(),
		Remote:    DefaultRemoteConfig(),
		Worktrees: DefaultWorktreesConfig(),
		Client:    DefaultClientConfig(),
	}
}

func defaultObservabilityConfig() ObservabilityConfig {
	return ObservabilityConfig{
		Enabled:           true,
		RetentionDays:     7,
		MaxGlobalBytes:    1 << 30,
		AgentProbeTimeout: DefaultObservabilityAgentProbeTimeout,
		Transcripts:       defaultObservabilityTranscriptConfig(),
		Pyroscope:         ObservabilityPyroscopeConfig{Port: 4040},
		Slow:              ObservabilitySlowConfig{StatementThreshold: time.Second, RequestThreshold: time.Second},
		Capture:           defaultCaptureConfig(),
		OTel: ObservabilityOTelConfig{
			Protocol:       OTelProtocolHTTPProtobuf,
			Traces:         true,
			Metrics:        true,
			SampleRatio:    1,
			MetricInterval: time.Minute,
			ServiceName:    "compozy-daemon",
			SlowDBWriteMS:  50,
		},
	}
}

func defaultObservabilityTranscriptConfig() ObservabilityTranscriptConfig {
	return ObservabilityTranscriptConfig{Enabled: true, SegmentBytes: 1 << 20, MaxBytesPerSession: 256 << 20}
}

func defaultLogConfig() LogConfig {
	return LogConfig{
		Level: configLogLevelInfo, MaxSizeMB: 10, MaxBackups: 5, MaxAgeDays: 30, CompressBackups: true,
	}
}
