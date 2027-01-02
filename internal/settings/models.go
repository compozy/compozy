package settings

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/cmdpalette"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/config/lifecycle"
	diagnosticcontract "github.com/compozy/compozy/internal/diagnosticcontract"
	hookspkg "github.com/compozy/compozy/internal/hooks"
	"github.com/compozy/compozy/internal/windowmanager"
)

// ScopeKind identifies the supported settings scope.
type ScopeKind string

const (
	// ScopeUser selects the user-wide Compozy home scope.
	ScopeUser ScopeKind = "user"
	// ScopeWorkspace selects one workspace-local overlay scope.
	ScopeWorkspace ScopeKind = "workspace"
	// ScopeProfile selects one personal profile overlay scope.
	ScopeProfile ScopeKind = "profile"
	// ScopeAgent selects one effective agent-local overlay scope.
	ScopeAgent ScopeKind = "agent"
)

// Validate ensures the requested settings scope is supported.
func (s ScopeKind) Validate() error {
	switch s {
	case ScopeUser, ScopeProfile, ScopeWorkspace, ScopeAgent:
		return nil
	default:
		return fmt.Errorf("settings: invalid scope %q", s)
	}
}

func (s ScopeKind) configWriteScope() compozyconfig.WriteScope {
	if s == ScopeProfile {
		return compozyconfig.WriteScopeProfile
	}
	if s == ScopeWorkspace {
		return compozyconfig.WriteScopeWorkspace
	}
	return compozyconfig.WriteScopeUser
}

// WriteTargetKind identifies the semantic persistence target for one mutation.
type WriteTargetKind = compozyconfig.WriteTargetKind

const (
	// WriteTargetGlobalConfig persists to `~/.compozy/config.toml`.
	WriteTargetGlobalConfig = compozyconfig.WriteTargetGlobalConfig
	// WriteTargetProfileConfig persists to `~/.compozy/profiles/<name>/config.toml`.
	WriteTargetProfileConfig = compozyconfig.WriteTargetProfileConfig
	// WriteTargetWorkspaceConfig persists to `<workspace>/.compozy/config.toml`.
	WriteTargetWorkspaceConfig = compozyconfig.WriteTargetWorkspaceConfig
	// WriteTargetWorkspaceProfileConfig identifies the read-only workspace profile config layer.
	WriteTargetWorkspaceProfileConfig WriteTargetKind = "workspace-profile-config"
	// WriteTargetGlobalMCPSidecar persists to `~/.compozy/mcp.json`.
	WriteTargetGlobalMCPSidecar = compozyconfig.WriteTargetGlobalMCPSidecar
	// WriteTargetProfileMCPSidecar persists to `~/.compozy/profiles/<name>/mcp.json`.
	WriteTargetProfileMCPSidecar = compozyconfig.WriteTargetProfileMCPSidecar
	// WriteTargetWorkspaceMCPSidecar persists to `<workspace>/.compozy/mcp.json`.
	WriteTargetWorkspaceMCPSidecar = compozyconfig.WriteTargetWorkspaceMCPSidecar
	// WriteTargetWorkspaceProfileMCPSidecar identifies the read-only workspace profile MCP layer.
	WriteTargetWorkspaceProfileMCPSidecar WriteTargetKind = "workspace-profile-mcp-sidecar"
	// WriteTargetGlobalAgentFile persists to `~/.compozy/agents/<name>/AGENT.md`.
	WriteTargetGlobalAgentFile WriteTargetKind = "global-agent-file"
	// WriteTargetWorkspaceAgentFile persists to `<root>/.compozy/agents/<name>/AGENT.md`.
	WriteTargetWorkspaceAgentFile WriteTargetKind = "workspace-agent-file"
)

// SectionName names one section-oriented settings resource.
type SectionName string

const (
	// SectionGeneral exposes daemon-wide runtime and machine settings.
	SectionGeneral SectionName = "general"
	// SectionPersona exposes profile-layerable agent and provider defaults.
	SectionPersona SectionName = "persona"
	// SectionRoles exposes background role routing settings.
	SectionRoles SectionName = "roles"
	// SectionSkills exposes global skills-engine settings.
	SectionSkills SectionName = "skills"
	// SectionAlwaysOn groups user settings for autonomous work.
	SectionAlwaysOn SectionName = "always-on"
	// SectionAutomation exposes automation engine settings.
	SectionAutomation SectionName = "automation"
	// SectionWindowManager exposes daemon-owned window behavior defaults.
	SectionWindowManager SectionName = "window-manager"
	// SectionCmdPalette exposes command-palette personalization controls.
	SectionCmdPalette SectionName = "cmd-palette"
	// SectionAttention exposes operator attention delivery settings.
	SectionAttention SectionName = "attention"
	// SectionShell exposes operator shell preferences.
	SectionShell         SectionName = "shell"
	SectionProviderUsage SectionName = "provider-usage"
	// SectionProviderAdapters exposes the managed ACP adapter policy.
	SectionProviderAdapters SectionName = "provider-adapters"
	// SectionObservability exposes observe and transcript settings.
	SectionObservability SectionName = "observability"
	// SectionHooksExtensions exposes hook declarations plus extension policy.
	SectionHooksExtensions SectionName = "hooks-extensions"
	SectionMarketplace     SectionName = "marketplace"
)

// CollectionName names one collection-oriented settings resource.
type CollectionName string

const (
	// CollectionProviders exposes the provider catalog.
	CollectionProviders CollectionName = "providers"
	// CollectionMCPServers exposes the scoped MCP server catalog.
	CollectionMCPServers CollectionName = "mcp-servers"
	// CollectionHooks exposes config-defined hook declarations.
	CollectionHooks CollectionName = "hooks"
)

// TargetSelector selects one MCP persistence destination.
type TargetSelector string

const (
	// TargetAuto edits the highest-precedence definition in the selected scope.
	TargetAuto TargetSelector = "auto"
	// TargetConfig edits the TOML-backed source in the selected scope.
	TargetConfig TargetSelector = "config"
	// TargetSidecar edits the sidecar-backed source in the selected scope.
	TargetSidecar TargetSelector = "sidecar"
)

// Normalize returns the canonical selector, defaulting an omitted selector to auto.
func (s TargetSelector) Normalize() TargetSelector {
	trimmed := TargetSelector(strings.TrimSpace(string(s)))
	if trimmed == "" {
		return TargetAuto
	}
	return trimmed
}

// Validate reports malformed MCP target selectors instead of silently selecting auto.
func (s TargetSelector) Validate() error {
	normalized := s.Normalize()
	switch normalized {
	case TargetAuto, TargetConfig, TargetSidecar:
		return nil
	default:
		return validationError(fmt.Errorf("settings: unsupported MCP target selector %q", normalized))
	}
}

// MutationBehavior classifies how a mutation takes effect at runtime.
type MutationBehavior string

const (
	// MutationBehaviorAppliedNow reports a live-applied mutation.
	MutationBehaviorAppliedNow MutationBehavior = "applied_now"
	// MutationBehaviorRestartRequired reports a persisted mutation that needs restart.
	MutationBehaviorRestartRequired MutationBehavior = "restart_required"
	// MutationBehaviorActionTrigger reports a mutation that triggers an action.
	MutationBehaviorActionTrigger MutationBehavior = "action_trigger"
)

// SourceKind identifies one semantic resource source.
type SourceKind string

const (
	// SourceKindExtension identifies an extension-provided definition.
	SourceKindExtension SourceKind = "extension"
	// SourceKindBuiltinProvider identifies the builtin provider registry.
	SourceKindBuiltinProvider SourceKind = "builtin-provider"
	// SourceKindGlobalConfig identifies the global TOML config.
	SourceKindGlobalConfig SourceKind = "global-config"
	// SourceKindProfileConfig identifies a personal profile TOML config.
	SourceKindProfileConfig SourceKind = "profile-config"
	// SourceKindWorkspaceConfig identifies the workspace TOML config.
	SourceKindWorkspaceConfig SourceKind = "workspace-config"
	// SourceKindWorkspaceProfileConfig identifies a repository profile TOML config.
	SourceKindWorkspaceProfileConfig SourceKind = "workspace-profile-config"
	// SourceKindGlobalMCPSidecar identifies the global MCP JSON sidecar.
	SourceKindGlobalMCPSidecar SourceKind = "global-mcp-sidecar"
	// SourceKindProfileMCPSidecar identifies a personal profile MCP JSON sidecar.
	SourceKindProfileMCPSidecar SourceKind = "profile-mcp-sidecar"
	// SourceKindWorkspaceMCPSidecar identifies the workspace MCP JSON sidecar.
	SourceKindWorkspaceMCPSidecar SourceKind = "workspace-mcp-sidecar"
	// SourceKindWorkspaceProfileMCPSidecar identifies a repository profile MCP sidecar.
	SourceKindWorkspaceProfileMCPSidecar SourceKind = "workspace-profile-mcp-sidecar"
	// SourceKindGlobalAgentFile identifies a global AGENT.md frontmatter source.
	SourceKindGlobalAgentFile SourceKind = "global-agent-file"
	// SourceKindWorkspaceAgentFile identifies a workspace/additional AGENT.md frontmatter source.
	SourceKindWorkspaceAgentFile SourceKind = "workspace-agent-file"
)

// SectionRequest identifies one section read.
type SectionRequest struct {
	Section       SectionName
	Scope         ScopeKind
	WorkspaceID   string
	ProfileName   string
	AgentName     string
	ClientID      string
	ClientProfile cmdpalette.ProfileLens
}

// SectionUpdateRequest identifies one section mutation.
type SectionUpdateRequest struct {
	Marketplace *compozyconfig.MarketplaceCatalogConfig
	SectionRequest
	ExpectedRevision               string
	General                        *GeneralSettings
	CanChangeNativeApps            bool
	Persona                        *compozyconfig.DefaultsConfig
	Roles                          *RolesUpdate
	Skills                         *compozyconfig.SkillsConfig
	SkillSourcesOverride           *SkillSourcesOverride
	AlwaysOn                       *AlwaysOnPatch
	Automation                     *AutomationSettings
	WindowManager                  *compozyconfig.WindowManagerConfig
	WindowManagerPreserveShortcuts bool
	WindowManagerPlainShortcuts    bool
	WindowManagerShortcuts         *map[string]windowmanager.ShortcutBinding
	WindowManagerGlobalShortcuts   *map[string]string
	WindowManagerAliases           *map[string]string
	Overwrite                      bool
	CmdPalette                     *CmdPaletteUpdate
	Attention                      *AttentionSettings
	ReplaceAttentionWorkspaceMutes bool
	ProviderUsage                  *compozyconfig.ProviderUsageConfig
	ProviderAdapters               *compozyconfig.ProviderAdaptersConfig
	Shell                          *compozyconfig.ShellConfig
	Observability                  *compozyconfig.ObservabilityConfig
	HooksExtensions                *compozyconfig.ExtensionsConfig
}

// OptionalStringList is the settings-domain tri-state for one overlay list.
type OptionalStringList struct {
	Present bool
	Null    bool
	Value   []string
}

// SkillSourcesOverride carries independent source-policy mutations for one overlay.
type SkillSourcesOverride struct {
	Sources       OptionalStringList
	CustomSources OptionalStringList
}

// CollectionRequest identifies one collection read.
type CollectionRequest struct {
	SkipRuntimeStatus   bool
	CachedRuntimeStatus bool
	// RefreshRuntimeStatus lets the settings page request a refresh. Passive status reads never set it.
	RefreshRuntimeStatus bool
	Owner                string
	Collection           CollectionName
	Scope                ScopeKind
	WorkspaceID          string
	ProfileName          string
}

// CollectionItemPutRequest identifies one collection upsert.
type CollectionItemPutRequest struct {
	CollectionRequest
	Name                  string
	Target                TargetSelector
	Provider              *ProviderSettings
	ProviderModelCuration *ProviderModelCurationRequest
	ProviderSecrets       []ProviderSecretWrite
	MCPServer             *compozyconfig.MCPServer
	MCPSecrets            MCPSecretValues
	MCPSecretPreservation MCPSecretPreservation
	MCPEnvPreservation    []string
	Hook                  *hookspkg.HookDecl
}

// CollectionItemDeleteRequest identifies one collection delete.
type CollectionItemDeleteRequest struct {
	CollectionRequest
	Name   string
	Target TargetSelector
}

// SectionEnvelope returns one typed section payload.
type SectionEnvelope struct {
	Marketplace      *compozyconfig.MarketplaceCatalogConfig
	Section          SectionName
	Scope            ScopeKind
	Revision         string
	WorkspaceID      string
	ProfileName      string
	AgentName        string
	ClientID         string
	ClientProfile    cmdpalette.ProfileLens
	AvailableScopes  []ScopeKind
	General          *GeneralSection
	Persona          *PersonaSection
	Roles            *RolesSection
	Skills           *SkillsSection
	AlwaysOn         *AlwaysOnSection
	Automation       *AutomationSection
	WindowManager    *WindowManagerSection
	CmdPalette       *CmdPaletteSection
	Attention        *AttentionSection
	ProviderUsage    *ProviderUsageSection
	ProviderAdapters *ProviderAdaptersSection
	Shell            *ShellSection
	Observability    *ObservabilitySection
	HooksExtensions  *HooksExtensionsSection
}

// CollectionEnvelope returns one typed collection payload.
type CollectionEnvelope struct {
	Collection      CollectionName
	Scope           ScopeKind
	WorkspaceID     string
	ProfileName     string
	AvailableScopes []ScopeKind
	Providers       []ProviderItem
	MCPServers      []MCPServerItem
	Hooks           []HookItem
}

// MutationResult reports the semantic outcome of one settings mutation.
type MutationResult struct {
	Section         SectionName      `json:"section"`
	Scope           ScopeKind        `json:"scope"`
	WriteTarget     WriteTargetKind  `json:"write_target,omitempty"`
	WorkspaceID     string           `json:"workspace_id,omitempty"`
	ProfileName     string           `json:"profile,omitempty"`
	AgentName       string           `json:"agent_name,omitempty"`
	Behavior        MutationBehavior `json:"behavior"`
	Applied         bool             `json:"applied"`
	RestartRequired bool             `json:"restart_required"`
	RestartScope    string           `json:"restart_scope,omitempty"`
	WarningCodes    []string         `json:"warning_codes,omitempty"`
	Warnings        []string         `json:"warnings,omitempty"`
	Lifecycle       lifecycle.Lifecycle
	DiffClass       lifecycle.DiffClass
	MCPServer       *MCPServerItem   `json:"-"`
	Revision        string           `json:"revision,omitempty"`
	Envelope        *SectionEnvelope `json:"-"`
	writePath       string
	projectWrite    *ProjectDeclaration
	projectionErr   error
	hasLiveChanges  bool
}

// MutationDescriptor identifies the changed fields or action behind one mutation.
type MutationDescriptor struct {
	Section       SectionName
	ChangedFields []string
	Action        string
}

func mutationResultAtPath(result MutationResult, path string) MutationResult {
	result.writePath = path
	return result
}

// MutationClassification reports the classified runtime behavior for one mutation.
type MutationClassification struct {
	Behavior        MutationBehavior
	Applied         bool
	RestartRequired bool
	RestartScope    string
	Lifecycle       lifecycle.Lifecycle
	DiffClass       lifecycle.DiffClass
}

// ApplyResult is the public config-apply outcome returned by mutation, reload,
// and reconcile paths after the attempt is persisted.
type ApplyResult struct {
	Record          ApplyRecord
	Section         SectionName
	Scope           ScopeKind
	Revision        string
	Envelope        *SectionEnvelope
	WriteTarget     WriteTargetKind
	WorkspaceID     string
	ProfileName     string
	AgentName       string
	Applied         bool
	NextAction      lifecycle.NextAction
	RestartRequired bool
	RestartScope    string
	WarningCodes    []string
	Warnings        []string
	PartialFailures []ApplyFailure
	Skipped         bool
	SkippedReason   string
	MCPServer       *MCPServerItem `json:"-"`
}

// ApplyFailure reports one subsystem failure after the desired config was written.
type ApplyFailure struct {
	Subsystem  string
	Diagnostic diagnosticcontract.DiagnosticItem
}

// ApplyRecord is one persisted config_apply_records row.
type ApplyRecord struct {
	ID          string
	DesiredHash string
	ActiveHash  string
	Generation  int64
	Actor       string
	WriteTarget WriteTargetKind
	WritePath   string
	DiffClass   lifecycle.DiffClass
	Status      lifecycle.Status
	Lifecycle   lifecycle.Lifecycle
	NextAction  lifecycle.NextAction
	Diagnostics []diagnosticcontract.DiagnosticItem
	CreatedAt   time.Time
	AppliedAt   *time.Time
	UpdatedAt   time.Time
}

// ApplyRecordFilter selects apply-record history rows.
type ApplyRecordFilter struct {
	Status lifecycle.Status
	Actor  string
	Limit  int
}

// ApplyRecordStore persists config apply attempts.
type ApplyRecordStore interface {
	CreateApplyRecord(ctx context.Context, record ApplyRecord) (ApplyRecord, error)
	UpdateApplyRecord(ctx context.Context, record ApplyRecord) (ApplyRecord, error)
	ListApplyRecords(ctx context.Context, filter ApplyRecordFilter) ([]ApplyRecord, error)
	LatestAppliedRecord(ctx context.Context) (*ApplyRecord, error)
}
