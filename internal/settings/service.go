package settings

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/compozy/compozy/internal/cmdpalette"
	compozyconfig "github.com/compozy/compozy/internal/config"
	mcpauth "github.com/compozy/compozy/internal/mcp/auth"
	"github.com/compozy/compozy/internal/modelcatalog"
	profilepkg "github.com/compozy/compozy/internal/profile"
	authproviders "github.com/compozy/compozy/internal/providers"
	"github.com/compozy/compozy/internal/runtimemcp"
	skillspkg "github.com/compozy/compozy/internal/skills"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/subprocess"
	"github.com/compozy/compozy/internal/vault"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

// WorkspaceResolver resolves and lists registered workspaces for settings flows.
type WorkspaceResolver interface {
	Resolve(ctx context.Context, idOrNameOrPath string) (workspacepkg.ResolvedWorkspace, error)
	List(ctx context.Context) ([]workspacepkg.Workspace, error)
}

// ProfileResolver resolves an active profile name to its stable owner id.
type ProfileResolver interface {
	AvailableProfileID(ctx context.Context, name string) (string, error)
}

// ActiveProfileResolver resolves the installation-wide profile whose config layer is active
// and the lifecycle operation that still reserves it.
//
// The daemon reads it per request, so `compozy profile use` applies to the next config read
// instead of waiting for a restart or a new generation.
//
// The layer carries the unresolved verdict: a profile whose layer cannot be resolved must
// fail the read loudly instead of degrading to a global-only view that looks final.
type ActiveProfileResolver interface {
	ActiveProfileLayer(ctx context.Context) (profilepkg.ActiveLayer, error)
}

// AttentionWorkspaceMuteStore persists workspace mutes by stable profile owner.
type AttentionWorkspaceMuteStore interface {
	ListAttentionWorkspaceMutes(ctx context.Context, profileID string) ([]string, error)
	ReplaceAttentionWorkspaceMutes(ctx context.Context, profileID string, workspaceIDs []string) error
}

// GeneralRuntimeProvider returns general daemon runtime metadata.
type GeneralRuntimeProvider interface {
	GeneralRuntimeStatus(ctx context.Context) (DaemonRuntimeStatus, error)
}

// SkillsRuntime exposes the global skills registry state used by settings.
type SkillsRuntime interface {
	List() []*skillspkg.Skill
	ForAgent(
		ctx context.Context,
		resolved *workspacepkg.ResolvedWorkspace,
		agentName string,
	) ([]*skillspkg.Skill, error)
	SetEnabled(name string, resolved *workspacepkg.ResolvedWorkspace, enabled bool) error
	SetEnabledForAgent(name string, resolved *workspacepkg.ResolvedWorkspace, agentName string, enabled bool) error
}

// SkillsDiagnosticsRuntime optionally exposes resolver diagnostics for settings.
type SkillsDiagnosticsRuntime interface {
	SkillDiagnostics(
		ctx context.Context,
		resolved *workspacepkg.ResolvedWorkspace,
		agentName string,
	) ([]skillspkg.SkillDiagnostic, error)
}

// SkillsWorkspaceRuntime optionally exposes exact profile/workspace projections.
type SkillsWorkspaceRuntime interface {
	ForWorkspace(ctx context.Context, resolved *workspacepkg.ResolvedWorkspace) ([]*skillspkg.Skill, error)
}

// SkillsSourcesRuntime optionally exposes daemon-owned per-root discovery measurements.
type SkillsSourcesRuntime interface {
	SkillSourceRoots(
		ctx context.Context,
		resolved *workspacepkg.ResolvedWorkspace,
	) ([]skillspkg.SkillSourceRootStatus, error)
}

// AutomationRuntimeProvider returns automation runtime metadata.
type AutomationRuntimeProvider interface {
	AutomationRuntimeStatus(ctx context.Context) (AutomationRuntimeStatus, error)
}

// ObservabilityRuntimeProvider returns observability runtime metadata.
type ObservabilityRuntimeProvider interface {
	ObservabilityRuntimeStatus(ctx context.Context) (ObservabilityRuntimeStatus, error)
}

// ExtensionStatusProvider returns installed extension summaries.
type ExtensionStatusProvider interface {
	InstalledExtensions(ctx context.Context) ([]InstalledExtension, error)
}

// TransportParityProvider returns settings transport parity metadata.
type TransportParityProvider interface {
	TransportParityStatus(ctx context.Context) (TransportParityStatus, error)
}

// CmdPaletteCatalog returns the profile/workspace/client command catalog used by shortcut settings.
type CmdPaletteCatalog interface {
	Catalog(context.Context, cmdpalette.CatalogRequest) (cmdpalette.Catalog, error)
}

// MCPAuthRuntimeProvider owns daemon-mediated MCP OAuth sessions and status.
type MCPAuthRuntimeProvider interface {
	MCPAuthStatus(ctx context.Context, target mcpauth.Target, server compozyconfig.MCPServer) (mcpauth.Status, error)
	MCPAuthBegin(
		ctx context.Context,
		target mcpauth.Target,
		server compozyconfig.MCPServer,
		callbackURL string,
	) (mcpauth.BeginResult, error)
	MCPAuthBeginStepUp(
		ctx context.Context,
		target mcpauth.Target,
		server compozyconfig.MCPServer,
		callbackURL string,
		approvedScopes []string,
		approved bool,
	) (mcpauth.BeginResult, error)
	MCPAuthExchange(
		ctx context.Context,
		target mcpauth.Target,
		server compozyconfig.MCPServer,
		input mcpauth.ExchangeInput,
	) (mcpauth.Status, error)
	MCPAuthCallbackTarget(callbackURL string) (mcpauth.Target, error)
	MCPAuthCompleteCallback(
		ctx context.Context,
		target mcpauth.Target,
		server compozyconfig.MCPServer,
		callbackURL string,
	) (mcpauth.Status, error)
	MCPAuthInvalidate(target mcpauth.Target) error
	MCPAuthDeleteState(ctx context.Context, target mcpauth.Target) error
	MCPAuthLogout(
		ctx context.Context,
		target mcpauth.Target,
		server compozyconfig.MCPServer,
	) (mcpauth.Status, error)
}

// MCPRuntimeProvider returns daemon-observed runtime probe status for settings rows.
type MCPRuntimeProvider interface {
	MCPServerRuntimeStatus(
		ctx context.Context,
		target mcpauth.Target,
		server compozyconfig.MCPServer,
	) (MCPServerRuntimeStatus, error)
}

// MCPCachedRuntimeProvider returns a bounded observation without contacting a server.
type MCPCachedRuntimeProvider interface {
	MCPServerCachedRuntimeStatus(
		context.Context,
		mcpauth.Target,
		compozyconfig.MCPServer,
	) (MCPServerRuntimeStatus, error)
}

// MCPRefreshingRuntimeProvider coalesces stale observations by definition and caller scope.
type MCPRefreshingRuntimeProvider interface {
	InvalidateMCPServerRuntimeStatus(mcpauth.Target)
	MCPServerRefreshingRuntimeStatus(
		context.Context, mcpauth.Target, compozyconfig.MCPServer, func(context.Context),
	) (MCPServerRuntimeStatus, error)
}

// ConfigRuntimeApplier reconciles a validated config snapshot with daemon-owned runtime state.
type ConfigRuntimeApplier interface {
	// ApplyActiveConfig installs a fully projected next-active snapshot, not the persisted desired
	// config. base is the profile-free global layer captured for the same generation.
	ApplyActiveConfig(
		ctx context.Context,
		snap *compozyconfig.Config,
		base *compozyconfig.Config,
	) []ApplyFailure
}

// ProviderSecretStore stores provider-bound secrets and returns redacted metadata.
type ProviderSecretStore interface {
	GetMetadata(ctx context.Context, ref string) (vault.Metadata, error)
	ResolveRef(ctx context.Context, ref string) (string, error)
	PutSecret(ctx context.Context, ref string, kind string, plaintext string) (vault.Metadata, error)
	DeleteSecret(ctx context.Context, ref string) error
}

// MCPDefinitionWriter persists one MCP definition to its selected config target.
type MCPDefinitionWriter func(
	ctx context.Context,
	homePaths compozyconfig.HomePaths,
	workspaceRoot string,
	name string,
	target compozyconfig.WriteTarget,
	server compozyconfig.MCPServer,
) error

// MCPDefinitionRetirer retires volatile state owned by a deleted workspace MCP definition.
type MCPDefinitionRetirer interface {
	ForgetMCPServer(workspaceID string, serverName string)
}

// Dependencies captures the runtime dependencies required by the settings service.
type Dependencies struct {
	ProjectConsent              ProjectConsentWriter
	RuntimeMCPInventory         RuntimeMCPInventory
	RuntimeMCPContext           func() (runtimemcp.ReadContext, error)
	MCPConsent                  MCPConsentProvider
	WorkspaceMCPApprovals       WorkspaceMCPApprovalRecorder
	ShellScopeRevisions         ShellScopeRevisionStore
	WorkspaceResolver           WorkspaceResolver
	ProfileResolver             ProfileResolver
	ActiveProfileResolver       ActiveProfileResolver
	AttentionWorkspaceMutes     AttentionWorkspaceMuteStore
	GeneralRuntime              GeneralRuntimeProvider
	SkillsRuntime               SkillsRuntime
	AutomationRuntime           AutomationRuntimeProvider
	ObservabilityRuntime        ObservabilityRuntimeProvider
	Extensions                  ExtensionStatusProvider
	TransportParity             TransportParityProvider
	CmdPalette                  CmdPaletteCatalog
	MCPAuth                     MCPAuthRuntimeProvider
	MCPRuntime                  MCPRuntimeProvider
	MCPExtensions               MCPExtensionDefinitionResolver
	MCPExtensionManagement      MCPExtensionManagement
	MCPDefinitionWriter         MCPDefinitionWriter
	MCPDefinitionRetirer        MCPDefinitionRetirer
	ModelCatalog                modelcatalog.Service
	RuntimeApplier              ConfigRuntimeApplier
	ProviderSecrets             ProviderSecretStore
	EventSummaries              store.EventSummaryStore
	ApplyRecords                ApplyRecordStore
	BootProfile                 *BootProfileState
	RestartActionAvailable      bool
	LogTailAvailable            bool
	CommandLookPath             func(string) (string, error)
	ProviderAuthCommandResolver authproviders.ProviderAuthCommandResolver
	// ProviderAuthVerdicts supplies the last live native_cli sign-in verdicts; nil reports none.
	ProviderAuthVerdicts *authproviders.AuthVerdicts
	LookupEnv            func(string) (string, bool)
}

type ShellScopeRevisionStore interface {
	GetAppMetadata(context.Context, string) (string, bool, error)
	SetAppMetadata(context.Context, string, string) error
}

type service struct {
	projectConsent              ProjectConsentWriter
	mcpMutationMu               sync.Mutex
	mcpProbeMu                  sync.RWMutex
	mcpProbeGeneration          uint64
	runtimeMCP                  RuntimeMCPInventory
	runtimeMCPContext           func() (runtimemcp.ReadContext, error)
	mcpConsent                  MCPConsentProvider
	workspaceMCPApprovals       WorkspaceMCPApprovalRecorder
	shellScopeRevisions         ShellScopeRevisionStore
	shellMu                     sync.Mutex
	homePaths                   compozyconfig.HomePaths
	workspaceResolver           WorkspaceResolver
	profileResolver             ProfileResolver
	activeProfileResolver       ActiveProfileResolver
	attentionWorkspaceMutes     AttentionWorkspaceMuteStore
	generalRuntime              GeneralRuntimeProvider
	skillsRuntime               SkillsRuntime
	automationRuntime           AutomationRuntimeProvider
	observabilityRuntime        ObservabilityRuntimeProvider
	extensions                  ExtensionStatusProvider
	transportParity             TransportParityProvider
	cmdPalette                  CmdPaletteCatalog
	mcpAuth                     MCPAuthRuntimeProvider
	mcpRuntime                  MCPRuntimeProvider
	mcpExtensions               MCPExtensionDefinitionResolver
	mcpExtensionManagement      MCPExtensionManagement
	mcpDefinitionWriter         MCPDefinitionWriter
	mcpDefinitionRetirer        MCPDefinitionRetirer
	modelCatalog                modelcatalog.Service
	runtimeApplier              ConfigRuntimeApplier
	providerSecrets             ProviderSecretStore
	eventSummaries              store.EventSummaryStore
	applyRecords                ApplyRecordStore
	bootProfile                 *BootProfileState
	profileRecovered            atomic.Bool
	activeConfig                activeConfigState
	attentionMu                 sync.RWMutex
	applyMu                     sync.Mutex
	profileTransitionMu         chan struct{}
	restartActionAvailable      bool
	logTailAvailable            bool
	commandLookPath             func(string) (string, error)
	providerAuthCommandResolver authproviders.ProviderAuthCommandResolver
	providerAuthVerdicts        *authproviders.AuthVerdicts
	lookupEnv                   func(string) (string, bool)
}

var _ Service = (*service)(nil)

// NewService constructs the daemon-facing settings orchestration service.
func NewService(homePaths compozyconfig.HomePaths, deps Dependencies) (Service, error) {
	if strings.TrimSpace(homePaths.HomeDir) == "" {
		return nil, errors.New("settings: home paths are required")
	}
	if deps.ProfileResolver == nil {
		return nil, errors.New("settings: profile resolver is required")
	}
	if deps.AttentionWorkspaceMutes == nil {
		return nil, errors.New("settings: attention workspace mute store is required")
	}

	commandLookPath := deps.CommandLookPath
	if commandLookPath == nil {
		commandLookPath = func(command string) (string, error) {
			return subprocess.ResolveExecutable(command, os.Environ(), "")
		}
	}
	providerAuthCommandResolver := deps.ProviderAuthCommandResolver
	if providerAuthCommandResolver == nil {
		providerAuthCommandResolver = authproviders.DefaultProviderAuthCommandResolver
	}
	lookupEnv := deps.LookupEnv
	if lookupEnv == nil {
		lookupEnv = os.LookupEnv
	}
	mcpDefinitionWriter := deps.MCPDefinitionWriter
	if mcpDefinitionWriter == nil {
		mcpDefinitionWriter = writeMCPDefinition
	}
	var bootProfile *BootProfileState
	if deps.BootProfile != nil {
		cloned := *deps.BootProfile
		cloned.Global = compozyconfig.CloneConfig(&cloned.Global)
		cloned.Config = compozyconfig.CloneConfig(&cloned.Config)
		bootProfile = &cloned
	}

	return &service{
		runtimeMCP:                  deps.RuntimeMCPInventory,
		runtimeMCPContext:           deps.RuntimeMCPContext,
		homePaths:                   homePaths,
		projectConsent:              deps.ProjectConsent,
		workspaceResolver:           deps.WorkspaceResolver,
		profileResolver:             deps.ProfileResolver,
		activeProfileResolver:       deps.ActiveProfileResolver,
		attentionWorkspaceMutes:     deps.AttentionWorkspaceMutes,
		shellScopeRevisions:         deps.ShellScopeRevisions,
		generalRuntime:              deps.GeneralRuntime,
		skillsRuntime:               deps.SkillsRuntime,
		automationRuntime:           deps.AutomationRuntime,
		observabilityRuntime:        deps.ObservabilityRuntime,
		extensions:                  deps.Extensions,
		transportParity:             deps.TransportParity,
		cmdPalette:                  deps.CmdPalette,
		mcpAuth:                     deps.MCPAuth,
		mcpConsent:                  deps.MCPConsent,
		workspaceMCPApprovals:       deps.WorkspaceMCPApprovals,
		mcpRuntime:                  deps.MCPRuntime,
		mcpExtensions:               deps.MCPExtensions,
		mcpExtensionManagement:      deps.MCPExtensionManagement,
		mcpDefinitionWriter:         mcpDefinitionWriter,
		mcpDefinitionRetirer:        deps.MCPDefinitionRetirer,
		modelCatalog:                deps.ModelCatalog,
		runtimeApplier:              deps.RuntimeApplier,
		providerSecrets:             deps.ProviderSecrets,
		eventSummaries:              deps.EventSummaries,
		applyRecords:                deps.ApplyRecords,
		bootProfile:                 bootProfile,
		profileTransitionMu:         make(chan struct{}, 1),
		restartActionAvailable:      deps.RestartActionAvailable,
		logTailAvailable:            deps.LogTailAvailable,
		commandLookPath:             commandLookPath,
		providerAuthCommandResolver: providerAuthCommandResolver,
		providerAuthVerdicts:        deps.ProviderAuthVerdicts,
		lookupEnv:                   lookupEnv,
	}, nil
}

func (s *service) normalizeReadScope(scope ScopeKind, workspaceID string) (ScopeKind, string, error) {
	normalized := cmp.Or(scope, ScopeUser)
	if err := normalized.Validate(); err != nil {
		return "", "", validationError(err)
	}

	trimmedWorkspaceID := strings.TrimSpace(workspaceID)
	if normalized == ScopeUser && trimmedWorkspaceID != "" {
		return "", "", conflictError(errors.New("settings: workspace_id requires workspace scope"))
	}
	return normalized, trimmedWorkspaceID, nil
}

func normalizeAgentName(agentName string) (string, error) {
	normalized := compozyconfig.NormalizeAgentName(agentName)
	if normalized == "" {
		return "", nil
	}
	if err := compozyconfig.ValidateAgentName(normalized); err != nil {
		return "", validationError(err)
	}
	return normalized, nil
}

func (s *service) resolveWorkspace(
	ctx context.Context,
	scope ScopeKind,
	workspaceID string,
) (*workspacepkg.ResolvedWorkspace, error) {
	trimmedWorkspaceID := strings.TrimSpace(workspaceID)
	if scope != ScopeWorkspace && scope != ScopeProfile && (scope != ScopeAgent || trimmedWorkspaceID == "") {
		return nil, nil
	}
	if scope == ScopeProfile && trimmedWorkspaceID == "" {
		return nil, nil
	}
	if trimmedWorkspaceID == "" {
		return nil, conflictError(errors.New("settings: workspace scope requires a workspace_id"))
	}
	if s.workspaceResolver == nil {
		return nil, errors.New("settings: workspace resolver is required for workspace scope")
	}

	resolved, err := s.workspaceResolver.Resolve(ctx, trimmedWorkspaceID)
	if err != nil {
		return nil, err
	}
	return &resolved, nil
}

func (s *service) loadConfig(
	ctx context.Context,
	scope ScopeKind,
	workspaceID string,
	profileName string,
) (compozyconfig.Config, *workspacepkg.ResolvedWorkspace, error) {
	normalizedScope, normalizedWorkspaceID, err := s.normalizeReadScope(scope, workspaceID)
	if err != nil {
		return compozyconfig.Config{}, nil, err
	}
	profileName, err = normalizeSettingsProfileName(normalizedScope, profileName)
	if err != nil {
		return compozyconfig.Config{}, nil, err
	}

	resolved, err := s.resolveWorkspace(ctx, normalizedScope, normalizedWorkspaceID)
	if err != nil {
		return compozyconfig.Config{}, nil, err
	}

	options := make([]compozyconfig.LoadOption, 0, 3)
	if resolved != nil {
		options = append(options, compozyconfig.WithWorkspaceRoot(resolved.RootDir))
	}
	if profileName != "" {
		options = append(options, compozyconfig.WithProfile(profileName))
	}
	cfg, loadErr := s.loadConfigWithOptions(options)
	return cfg, resolved, loadErr
}

// loadConfigWithOptions reads the configuration layers. A configuration whose default
// provider is disabled while another provider waits to become the default only validates
// after the restart that applies it, so the reader keeps the pending state instead of
// failing every unrelated read.
func (s *service) loadConfigWithOptions(
	options []compozyconfig.LoadOption,
) (compozyconfig.Config, error) {
	cfg, loadErr := compozyconfig.LoadForHome(s.homePaths, options...)
	if loadErr == nil {
		return cfg, nil
	}
	pending, pendingErr := compozyconfig.LoadForHome(
		s.homePaths,
		append(options, compozyconfig.WithPendingProviderDefault())...,
	)
	if pendingErr != nil {
		return compozyconfig.Config{}, loadErr
	}
	return pending, nil
}

func workspaceConfigPath(root string) string {
	return filepath.Join(strings.TrimSpace(root), compozyconfig.DirName, compozyconfig.ConfigName)
}
