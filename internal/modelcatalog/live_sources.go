package modelcatalog

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/vault"
)

const (
	liveSourcesOpenAIEnvName        = "OPENAI_API_KEY"
	liveSourcesAgyKey               = "agy"
	liveSourcesClaudeKey            = "claude"
	liveSourcesCodexKey             = "codex"
	liveSourcesCopilotKey           = "copilot"
	liveSourcesCursorKey            = "cursor"
	liveSourcesOllamaKey            = "ollama"
	liveSourcesOpenaiKey            = "openai"
	liveSourcesOpencodeKey          = "opencode"
	liveSourcesOpenrouterKey        = "openrouter"
	liveSourcesVercelAIGatewayValue = "vercel-ai-gateway"
)

const (
	// DefaultLiveDiscoveryTimeout allows cold ACP subprocess initialization.
	DefaultLiveDiscoveryTimeout = 60 * time.Second
	// DefaultLiveDiscoveryTTL is the refresh interval for dynamic provider and extension discovery.
	DefaultLiveDiscoveryTTL     = 5 * time.Minute
	maxLiveDiscoveryPayloadSize = 8 << 20
)

// ProviderSecretResolver resolves provider credential refs for live discovery.
type ProviderSecretResolver interface {
	ResolveRef(ctx context.Context, ref string) (string, error)
}

// ProviderCredentialSlotResolver selects the credentials that one profile uses for a provider.
// It fails for a profile that it cannot resolve, so discovery never uses the account of another owner.
type ProviderCredentialSlotResolver interface {
	ResolveCredentialSlots(
		ctx context.Context,
		providerID string,
		profileID string,
		slots []compozyconfig.ProviderCredentialSlot,
	) ([]compozyconfig.ProviderCredentialSlot, error)
}

// ProfileProviderConfigResolver applies profile-specific provider config overrides
// (such as auth_mode = "bound_secret") without mutating the shared base config.
type ProfileProviderConfigResolver interface {
	ResolveProviderConfig(
		ctx context.Context,
		providerID string,
		profileID string,
		base compozyconfig.ProviderConfig,
	) (compozyconfig.ProviderConfig, error)
}

// EnvSecretResolver resolves env: secret refs from an environment lookup.
type EnvSecretResolver struct {
	LookupEnv func(string) (string, bool)
}

var _ ProviderSecretResolver = EnvSecretResolver{}

// ResolveRef resolves one env-backed provider credential ref.
func (r EnvSecretResolver) ResolveRef(ctx context.Context, ref string) (string, error) {
	if ctx == nil {
		return "", fmt.Errorf("model catalog: provider secret context is required")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	normalized := vault.NormalizeRef(ref)
	if !vault.IsEnvRef(normalized) {
		return "", fmt.Errorf("%w: %s", vault.ErrUnsupportedSecretRef, normalized)
	}
	envName, err := vault.EnvNameFromRef(normalized)
	if err != nil {
		return "", err
	}
	lookup := r.LookupEnv
	if lookup == nil {
		lookup = os.LookupEnv
	}
	value, ok := lookup(envName)
	if !ok || strings.TrimSpace(value) == "" {
		return "", fmt.Errorf("%w: env:%s", vault.ErrMissingSecret, envName)
	}
	return value, nil
}

// DiscoveryCommandRequest describes one timeout-bound discovery subprocess.
type DiscoveryCommandRequest struct {
	ProviderID string
	Command    string
	Args       []string
	Dir        string
	Env        []string
	Timeout    time.Duration
}

// DiscoveryCommandResult captures safe subprocess output for parsing.
type DiscoveryCommandResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

// DiscoveryCommandExecutor runs a provider discovery command.
type DiscoveryCommandExecutor interface {
	RunDiscoveryCommand(ctx context.Context, req DiscoveryCommandRequest) (DiscoveryCommandResult, error)
}

// ExecDiscoveryCommandExecutor runs discovery commands as subprocesses.
type ExecDiscoveryCommandExecutor struct{}

var _ DiscoveryCommandExecutor = ExecDiscoveryCommandExecutor{}

// LiveProviderSourcesConfig configures built-in provider live discovery sources.
type LiveProviderSourcesConfig struct {
	Providers      map[string]compozyconfig.ProviderConfig
	HomePaths      compozyconfig.HomePaths
	BaseEnv        []string
	SecretResolver ProviderSecretResolver
	// CredentialSlots applies the credentials of the profile. Nil keeps the configured ones.
	CredentialSlots     ProviderCredentialSlotResolver
	ProfileProviders    ProfileProviderConfigResolver
	HTTPClient          *http.Client
	CommandExecutor     DiscoveryCommandExecutor
	ACPProbe            ACPModelProbe
	CodexProbe          CodexModelProbe
	ProviderRouteSource acp.ProviderRouteSource
	DefaultTimeout      time.Duration
	RefreshTTL          time.Duration
	WorkingDir          string
}

// NewLiveProviderSources creates provider_live sources for known provider adapters.
func NewLiveProviderSources(cfg *LiveProviderSourcesConfig) ([]Source, error) {
	resolver := &compozyconfig.Config{Providers: cfg.Providers}
	providerSet := make(map[string]struct{})
	for providerID := range compozyconfig.BuiltinProviders() {
		if _, ok := liveProviderAdapters[providerID]; ok {
			providerSet[providerID] = struct{}{}
		}
	}
	for providerID, provider := range cfg.Providers {
		providerID = compozyconfig.CanonicalProviderName(providerID)
		if _, registered := liveProviderAdapterFor(providerID, provider); registered {
			providerSet[providerID] = struct{}{}
		}
	}
	providerIDs := slices.Sorted(maps.Keys(providerSet))
	sources := make([]Source, 0, len(providerIDs))
	for _, providerID := range providerIDs {
		if resolver.IsProviderDisabled(providerID) {
			continue
		}
		provider, err := resolver.ResolveProvider(providerID)
		if err != nil {
			return nil, fmt.Errorf("model catalog: resolve live provider %q: %w", providerID, err)
		}
		source, err := NewLiveProviderSource(providerID, provider, cfg)
		if err != nil {
			return nil, err
		}
		sources = append(sources, source)
	}
	return sources, nil
}

// NewLiveProviderSource creates one provider_live source.
func NewLiveProviderSource(
	providerID string,
	provider compozyconfig.ProviderConfig,
	cfg *LiveProviderSourcesConfig,
) (*LiveProviderSource, error) {
	trimmedProviderID := strings.TrimSpace(providerID)
	adapter, ok := liveProviderAdapterFor(trimmedProviderID, provider)
	if !ok {
		return nil, fmt.Errorf(
			"model catalog: live discovery adapter for provider %q is not registered",
			trimmedProviderID,
		)
	}
	sourceID := SourceKindProviderLiveID(trimmedProviderID)
	if err := ValidateSourceIdentity(sourceID, SourceKindProviderLive); err != nil {
		return nil, err
	}
	timeout := cfg.DefaultTimeout
	if timeout <= 0 {
		timeout = DefaultLiveDiscoveryTimeout
	}
	refreshTTL := cfg.RefreshTTL
	if refreshTTL <= 0 {
		refreshTTL = DefaultLiveDiscoveryTTL
	}
	executor := cfg.CommandExecutor
	if executor == nil {
		executor = ExecDiscoveryCommandExecutor{}
	}
	acpProbe := cfg.ACPProbe
	if acpProbe == nil {
		acpProbe = SessionACPModelProbe{}
	}
	codexProbe := cfg.CodexProbe
	if codexProbe == nil {
		codexProbe = AppServerCodexModelProbe{}
	}
	secretResolver := cfg.SecretResolver
	if secretResolver == nil {
		secretResolver = EnvSecretResolver{}
	}
	workingDir := strings.TrimSpace(cfg.WorkingDir)
	if workingDir == "" {
		resolvedDir, err := os.Getwd()
		if err != nil {
			return nil, fmt.Errorf("model catalog: resolve discovery working directory: %w", err)
		}
		workingDir = resolvedDir
	}
	return &LiveProviderSource{
		providerID:          trimmedProviderID,
		provider:            compozyconfig.CloneProviderConfig(provider),
		adapter:             adapter,
		sourceID:            sourceID,
		homePaths:           cfg.HomePaths,
		baseEnv:             slices.Clone(cfg.BaseEnv),
		secretResolver:      secretResolver,
		credentialSlots:     cfg.CredentialSlots,
		profileProviders:    cfg.ProfileProviders,
		httpClient:          cfg.HTTPClient,
		commandExecutor:     executor,
		acpProbe:            acpProbe,
		codexProbe:          codexProbe,
		providerRouteSource: cfg.ProviderRouteSource,
		defaultTimeout:      timeout,
		refreshTTL:          refreshTTL,
		workingDir:          workingDir,
	}, nil
}

// SourceKindProviderLiveID returns the stable source id for a live provider source.
func SourceKindProviderLiveID(providerID string) string {
	return string(SourceKindProviderLive) + ":" + strings.TrimSpace(providerID)
}

// LiveProviderSource performs provider model discovery for one provider.
type LiveProviderSource struct {
	providerID          string
	adapter             liveProviderAdapter
	sourceID            string
	homePaths           compozyconfig.HomePaths
	baseEnv             []string
	secretResolver      ProviderSecretResolver
	credentialSlots     ProviderCredentialSlotResolver
	profileProviders    ProfileProviderConfigResolver
	httpClient          *http.Client
	commandExecutor     DiscoveryCommandExecutor
	acpProbe            ACPModelProbe
	codexProbe          CodexModelProbe
	providerRouteSource acp.ProviderRouteSource
	defaultTimeout      time.Duration
	refreshTTL          time.Duration
	workingDir          string

	// providerMu guards the provider config and the discoveries it produced.
	providerMu sync.RWMutex
	provider   compozyconfig.ProviderConfig
	shared     map[sharedDiscoveryKey]sharedLiveDiscovery
}

var _ Source = (*LiveProviderSource)(nil)

// TTL returns the interval after which a catalog read should revalidate this
// live source in the background.
func (s *LiveProviderSource) TTL() time.Duration {
	if s == nil || s.refreshTTL <= 0 {
		return DefaultLiveDiscoveryTTL
	}
	return s.refreshTTL
}

// DiscoveryTimeout returns the configured deadline for this provider's live probe.
func (s *LiveProviderSource) DiscoveryTimeout() time.Duration {
	timeout, err := s.discoveryTimeout(s.providerSnapshot().Models.Discovery.Timeout)
	if err != nil {
		return s.defaultTimeout
	}
	return timeout
}

// BootstrapOnList reports whether the source should discover once before its first catalog projection.
func (s *LiveProviderSource) BootstrapOnList() bool {
	return s.adapter.bootstrapOnList
}

// ID returns the provider_live source id.
func (s *LiveProviderSource) ID() string {
	return s.sourceID
}

// Kind returns provider_live.
func (s *LiveProviderSource) Kind() SourceKind {
	return SourceKindProviderLive
}

// Priority returns the provider_live merge priority.
func (s *LiveProviderSource) Priority() int {
	return PriorityProviderLive
}

// ProviderIDs returns the single CompozyOS provider id this source owns.
func (s *LiveProviderSource) ProviderIDs() []string {
	return []string{s.providerID}
}

// RetainContextPartitions keeps invocation-local history for adapters that forbid stale transfer.
func (s *LiveProviderSource) RetainContextPartitions() bool {
	return s.adapter.retainContextPartitions
}

// ReplaceProvider atomically applies the provider config used by subsequent discovery calls.
func (s *LiveProviderSource) ReplaceProvider(provider compozyconfig.ProviderConfig) bool {
	next := compozyconfig.CloneProviderConfig(provider)
	s.providerMu.Lock()
	defer s.providerMu.Unlock()
	changed := s.discoveryConfigChanged(s.provider, next)
	s.provider = next
	if changed {
		s.shared = nil
	}
	return changed
}

// CloneWithProvider copies a live source with a staged provider configuration.
func (s *LiveProviderSource) CloneWithProvider(
	provider compozyconfig.ProviderConfig,
) (*LiveProviderSource, bool, error) {
	if s == nil {
		return nil, false, errors.New("model catalog: live provider source is required")
	}
	next := compozyconfig.CloneProviderConfig(provider)
	changed := s.discoveryConfigChanged(s.providerSnapshot(), next)
	clone, err := NewLiveProviderSource(s.providerID, next, &LiveProviderSourcesConfig{
		HomePaths:           s.homePaths,
		BaseEnv:             s.baseEnv,
		SecretResolver:      s.secretResolver,
		CredentialSlots:     s.credentialSlots,
		ProfileProviders:    s.profileProviders,
		HTTPClient:          s.httpClient,
		CommandExecutor:     s.commandExecutor,
		ACPProbe:            s.acpProbe,
		CodexProbe:          s.codexProbe,
		ProviderRouteSource: s.providerRouteSource,
		DefaultTimeout:      s.defaultTimeout,
		RefreshTTL:          s.refreshTTL,
		WorkingDir:          s.workingDir,
	})
	if err != nil {
		return nil, false, err
	}
	return clone, changed, nil
}

func (s *LiveProviderSource) discoveryConfigChanged(
	current compozyconfig.ProviderConfig,
	next compozyconfig.ProviderConfig,
) bool {
	if liveDiscoveryConfigChanged(current, next) {
		return true
	}
	return s.adapter.parseACPModelRows != nil &&
		providerModelMappingFingerprint(current.Models) != providerModelMappingFingerprint(next.Models)
}

func liveDiscoveryConfigChanged(
	current compozyconfig.ProviderConfig,
	next compozyconfig.ProviderConfig,
) bool {
	return strings.TrimSpace(current.Command) != strings.TrimSpace(next.Command) ||
		current.CommandIsBuiltin != next.CommandIsBuiltin ||
		current.RuntimeProviderName("") != next.RuntimeProviderName("") ||
		!reflect.DeepEqual(current.Models.Discovery, next.Models.Discovery) ||
		strings.TrimSpace(current.BaseURL) != strings.TrimSpace(next.BaseURL) ||
		current.EffectiveHarness() != next.EffectiveHarness() ||
		current.EffectiveAuthMode() != next.EffectiveAuthMode() ||
		current.EffectiveEnvPolicy() != next.EffectiveEnvPolicy() ||
		current.EffectiveHomePolicy() != next.EffectiveHomePolicy() ||
		!reflect.DeepEqual(current.EffectiveCredentialSlots(), next.EffectiveCredentialSlots())
}

func (s *LiveProviderSource) providerSnapshot() compozyconfig.ProviderConfig {
	s.providerMu.RLock()
	defer s.providerMu.RUnlock()
	return compozyconfig.CloneProviderConfig(s.provider)
}

// ListModels discovers live provider models. ACP-capable native providers use
// the model options advertised by the same bridge command used for launch.
func (s *LiveProviderSource) ListModels(ctx context.Context, opts ListOptions) ([]ModelRow, error) {
	if ctx == nil {
		return nil, fmt.Errorf("model catalog: live provider context is required")
	}
	if requested := strings.TrimSpace(opts.ProviderID); requested != "" && requested != s.providerID {
		return nil, nil
	}
	now := defaultNow(opts.Now)
	runtimeRouteID := s.currentRuntimeRouteID()
	rows, err := s.discover(ctx, opts.ExecutionContext, now)
	s.recordDiscovery(opts.ExecutionContext, runtimeRouteID, now, rows, err)
	return rows, err
}

// discover starts one external probe with the provider invocation and the credentials of the profile.
func (s *LiveProviderSource) discover(
	ctx context.Context,
	executionContext CatalogExecutionContext,
	now time.Time,
) ([]ModelRow, error) {
	provider, err := s.resolveProfileProvider(ctx, executionContext.ProfileID, s.providerSnapshot())
	if err != nil {
		return nil, err
	}
	target, err := s.discoveryTarget(provider)
	if err != nil {
		return nil, err
	}
	if err := s.verifyPlannedDiscoveryFingerprint(provider, target, executionContext.CommandFingerprint); err != nil {
		return nil, err
	}
	env, err := s.discoveryEnv(ctx, provider, executionContext.ProfileID)
	if err != nil {
		return nil, err
	}
	timeout := target.timeout
	if timeout <= 0 {
		timeout = s.defaultTimeout
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	switch target.kind {
	case liveDiscoveryHTTP:
		rows, err := s.listHTTP(runCtx, target.endpoint, env, timeout, now)
		if err != nil {
			return nil, err
		}
		return rows, nil
	case liveDiscoveryCommand:
		if isAutomaticOpenCodeDiscovery(s.providerID, provider) {
			return s.listOpenCode(
				runCtx,
				provider,
				env,
				executionContext.CommandFingerprint,
				timeout,
				now,
			)
		}
		rows, err := s.listCommand(runCtx, target.command, env, timeout, now)
		if err != nil {
			return nil, err
		}
		return rows, nil
	case liveDiscoveryACP:
		rows, err := s.listACP(
			runCtx,
			provider,
			target.command,
			env,
			executionContext.CommandFingerprint,
			timeout,
			now,
		)
		if err != nil {
			return nil, err
		}
		return rows, nil
	default:
		return nil, fmt.Errorf("model catalog: provider %q has no model discovery path", s.providerID)
	}
}
