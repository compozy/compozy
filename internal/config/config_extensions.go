package config

import (
	"time"

	"github.com/compozy/compozy/internal/resources"
)

const defaultSkillsPollInterval = 3 * time.Second

// SkillsConfig controls skill loading and discovery.
type SkillsConfig struct {
	Enabled                 bool          `toml:"enabled"`
	Sources                 []string      `toml:"sources,omitempty"`
	CustomSources           []string      `toml:"custom_sources,omitempty"`
	DisabledSkills          []string      `toml:"disabled_skills,omitempty"`
	PollInterval            time.Duration `toml:"poll_interval"`
	AllowedMarketplaceHooks []string      `toml:"allowed_marketplace_hooks,omitempty"`
}

func (c SkillsConfig) EffectivePollInterval() time.Duration {
	if c.PollInterval > 0 {
		return c.PollInterval
	}
	return defaultSkillsPollInterval
}

// ExtensionsConfig controls extension trust, sources, development, and resource policy.
type ExtensionsConfig struct {
	Trust     ExtensionsTrustConfig     `toml:"trust"`
	Sources   ExtensionsSourcesConfig   `toml:"sources"`
	Dev       ExtensionsDevConfig       `toml:"dev"`
	Resources ExtensionsResourcesConfig `toml:"resources,omitempty"`
}

// ExtensionsResourcesConfig controls resource publication policy for extensions.
type ExtensionsResourcesConfig struct {
	AllowedKinds           []resources.ResourceKind          `toml:"allowed_kinds,omitempty"`
	MaxScope               resources.ResourceScopeKind       `toml:"max_scope,omitempty"`
	SnapshotRateLimit      ExtensionsResourceRateLimitConfig `toml:"snapshot_rate_limit,omitempty"`
	OperatorWriteRateLimit ExtensionsResourceRateLimitConfig `toml:"operator_write_rate_limit,omitempty"`
}

// ExtensionsResourceRateLimitConfig controls one resource publication rate-limit bucket.
type ExtensionsResourceRateLimitConfig struct {
	Requests int           `toml:"requests"`
	Window   time.Duration `toml:"window"`
	Queue    int           `toml:"queue"`
}

// Config is the fully merged Compozy configuration.
type Config struct {
	project          projectState
	Cases            CasesConfig               `toml:"cases"`
	UserScope        UserScopeConfig           `toml:"user_scope"`
	ProviderProxy    ProviderProxyConfig       `toml:"provider_proxy"`
	ProviderUsage    ProviderUsageConfig       `toml:"provider_usage"`
	ProviderAdapters ProviderAdaptersConfig    `toml:"provider_adapters"`
	Credentials      CredentialsConfig         `toml:"credentials"`
	Vault            VaultConfig               `toml:"vault"`
	Subagents        SubagentsConfig           `toml:"subagents"`
	Daemon           DaemonConfig              `toml:"daemon"`
	HTTP             HTTPConfig                `toml:"http"`
	App              AppConfig                 `toml:"app"`
	Shell            ShellConfig               `toml:"shell"`
	Desktop          DesktopConfig             `toml:"desktop"`
	Attention        AttentionConfig           `toml:"attention"`
	WindowManager    WindowManagerConfig       `toml:"window_manager"`
	NativeApps       NativeAppsConfig          `toml:"native_apps"`
	Browser          BrowserConfig             `toml:"browser"`
	Terminal         TerminalConfig            `toml:"terminal"`
	CmdPalette       CmdPaletteConfig          `toml:"cmd_palette"`
	Defaults         DefaultsConfig            `toml:"defaults"`
	Agents           AgentsConfig              `toml:"agents"`
	Limits           LimitsConfig              `toml:"limits"`
	Session          SessionConfig             `toml:"session"`
	Permissions      PermissionsConfig         `toml:"permissions"`
	MCP              MCPConfig                 `toml:"mcp"`
	MCPServers       []MCPServer               `toml:"mcp_servers,omitempty"`
	Providers        map[string]ProviderConfig `toml:"providers"`
	ModelCatalog     ModelCatalogConfig        `toml:"model_catalog"`
	Marketplace      MarketplaceRuntimeConfig  `toml:"marketplace"`
	Observability    ObservabilityConfig       `toml:"observability"`
	Log              LogConfig                 `toml:"log"`
	Redact           RedactConfig              `toml:"redact"`
	Roles            RolesConfig               `toml:"roles"`
	RoleSources      RoleFieldSources          `toml:"-"                     json:"-"`
	Skills           SkillsConfig              `toml:"skills"`
	Extensions       ExtensionsConfig          `toml:"extensions"`
	Tools            ToolsConfig               `toml:"tools"`
	Automation       AutomationConfig          `toml:"automation"`
	Loops            LoopsConfig               `toml:"loops"`
	Goals            GoalsConfig               `toml:"goals"`
	Hooks            HooksConfig               `toml:"hooks"`
	Computers        ComputersConfig           `toml:"computers"`
	Remote           RemoteConfig              `toml:"remote"`
	Worktrees        WorktreesConfig           `toml:"worktrees"`
	Client           ClientConfig              `toml:"client"`
}
