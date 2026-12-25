package session

import (
	"context"
	"os"
	"slices"
	"strings"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/providerauth"
	"github.com/compozy/compozy/internal/providers"
)

const defaultAutomaticProviderProbeTimeout = 5 * time.Second

type automaticProviderReadiness int

const (
	automaticProviderNotReady automaticProviderReadiness = iota
	automaticProviderUnverified
	automaticProviderVerified
)

// automaticProviderPriority defines deterministic selection order when the
// operator leaves session defaults on Automatic (defaults.provider == "").
var automaticProviderPriority = []string{
	runtimeProviderClaude,
	runtimeProviderCodex,
	"agy",
	"gemini",
	runtimeMCPCopilot,
	"opencode",
	"cursor",
	"kimi-cli",
	runtimeMCPQwenCode,
	"pi",
	"openrouter",
	"vercel-ai-gateway",
	"xai",
	"moonshot",
	"zai",
}

func (m *Manager) automaticProviderTimeout() time.Duration {
	if m != nil && m.automaticProviderProbeTimeout > 0 {
		return m.automaticProviderProbeTimeout
	}
	return defaultAutomaticProviderProbeTimeout
}

type automaticProviderStartContext struct {
	profileName     string
	cwd             string
	commandOverride string
	sessionEnv      compozyconfig.SessionEnv
}

func (m *Manager) resolveAutomaticProvider(
	ctx context.Context,
	cfg *compozyconfig.Config,
	start automaticProviderStartContext,
) (string, error) {
	if cfg == nil {
		return "", nil
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if m.automaticProviderResolver != nil {
		resolved := compozyconfig.CanonicalProviderName(m.automaticProviderResolver(ctx, cfg))
		if err := ctx.Err(); err != nil {
			return "", err
		}
		return resolved, nil
	}
	candidates := automaticProviderCandidates(cfg)
	if len(candidates) == 0 {
		return "", nil
	}
	preStarter := providers.NewPreStarter(providers.WithAuthVerdicts(m.providerAuthVerdicts))
	baseEnv := os.Environ()
	start.commandOverride = strings.TrimSpace(start.commandOverride)
	var unverifiedFallback string
	for _, name := range candidates {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		readiness := m.automaticProviderCandidateReadiness(ctx, preStarter, cfg, name, start, baseEnv)
		switch readiness {
		case automaticProviderVerified:
			return name, nil
		case automaticProviderUnverified:
			if unverifiedFallback == "" {
				unverifiedFallback = name
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return unverifiedFallback, nil
}

func (m *Manager) automaticProviderCandidateReadiness(
	ctx context.Context,
	preStarter *providers.PreStarter,
	cfg *compozyconfig.Config,
	name string,
	start automaticProviderStartContext,
	baseEnv []string,
) automaticProviderReadiness {
	provider, err := cfg.ResolveProvider(name)
	if err != nil {
		return automaticProviderNotReady
	}
	if start.commandOverride != "" {
		provider.Command = start.commandOverride
	}
	start.sessionEnv = compozyconfig.MergeSessionEnv(provider.SessionEnv, start.sessionEnv)
	if strings.TrimSpace(provider.Command) != "" && len(start.sessionEnv) > 0 {
		cleanedCommand, cmdErr := start.sessionEnv.LaunchCommand(provider.Command)
		if cmdErr != nil {
			return automaticProviderNotReady
		}
		provider.Command = cleanedCommand
	}
	vault := providerSecretMetadataResolver{resolver: m.providerSecrets}
	provider, slotErr := providers.ProfileProviderConfig(
		ctx, name, start.profileName, provider, vault,
	)
	if slotErr != nil {
		return automaticProviderNotReady
	}
	commandEnv, envErr := providerauth.DiagnosticCommandEnv(ctx, m.homePaths, name, provider, start.cwd, baseEnv)
	if envErr != nil {
		return automaticProviderNotReady
	}
	probeCtx, cancel := context.WithTimeout(ctx, m.automaticProviderTimeout())
	defer cancel()
	commandEnv, cleanupSecrets, secretErr := m.prepareAutomaticProbeSecrets(
		probeCtx, name, start.profileName, provider, commandEnv,
	)
	if secretErr != nil {
		return automaticProviderNotReady
	}
	defer cleanupSecrets()

	probeEnv, launchProbeEnv, cleanupEnv, envPrepErr := m.prepareAutomaticProbeEnvs(
		probeCtx, name, provider, start, vault, commandEnv,
	)
	if envPrepErr != nil {
		return automaticProviderNotReady
	}
	defer cleanupEnv()
	return m.classifyAutomaticProviderCandidate(probeCtx, preStarter, name, provider, probeEnv, launchProbeEnv)
}

func (m *Manager) prepareAutomaticProbeEnvs(
	ctx context.Context,
	name string,
	provider compozyconfig.ProviderConfig,
	start automaticProviderStartContext,
	vault providerSecretMetadataResolver,
	commandEnv []string,
) (*providers.ProbeEnv, *providers.ProbeEnv, func(), error) {
	cleanup := func() {}
	if len(start.sessionEnv) > 0 || provider.VertexEnabled() {
		resolvedForEnv := compozyconfig.ResolvedAgent{
			Provider:    name,
			ProfileName: start.profileName,
			SessionEnv:  start.sessionEnv,
		}
		sessionBindings, err := m.injectSessionEnvironment(
			ctx,
			resolvedForEnv,
			providerSecretBindings{
				env:                commandEnv,
				injectedTargetEnvs: make(map[string]struct{}),
			},
		)
		if err != nil {
			return nil, nil, cleanup, err
		}
		cleanup = func() { runProviderSecretRedactions(sessionBindings.redactionCleanups) }
		provider.SessionEnv = start.sessionEnv
		if err := m.finalizeVertexEnvironment(ctx, &sessionBindings, name, provider, start.cwd); err != nil {
			cleanup()
			return nil, nil, func() {}, err
		}
		commandEnv = sessionBindings.env
	}

	launchEnv := slices.Clone(commandEnv)
	if strings.TrimSpace(provider.Command) != "" {
		parsed, err := compozyconfig.ParseLaunchCommand(provider.Command)
		if err != nil {
			cleanup()
			return nil, nil, func() {}, err
		}
		for _, assignment := range parsed.Environment {
			if envName, envVal, ok := strings.Cut(assignment, "="); ok && envName != "" {
				launchEnv = setSessionStartEnvValue(launchEnv, envName, envVal)
			}
		}
	}

	probeEnv := &providers.ProbeEnv{
		VertexEnvPrepared: true,
		ProviderName:      name,
		HomePaths:         m.homePaths,
		LookupEnv:         os.LookupEnv,
		Vault:             vault,
		CommandEnv:        commandEnv,
		CommandDir:        start.cwd,
		LookPath:          providerLookPath(commandEnv, start.cwd),
		ResolveCommand:    providers.DefaultProviderAuthCommandResolver,
		RunCommand:        providers.DefaultProviderAuthCommandRunner,
	}
	launchProbeEnv := *probeEnv
	launchProbeEnv.CommandEnv = launchEnv
	launchProbeEnv.LookPath = providerLookPath(launchEnv, start.cwd)
	return probeEnv, &launchProbeEnv, cleanup, nil
}

func (m *Manager) prepareAutomaticProbeSecrets(
	ctx context.Context,
	name string,
	profileName string,
	provider compozyconfig.ProviderConfig,
	commandEnv []string,
) ([]string, func(), error) {
	noop := func() {}
	if provider.EffectiveAuthMode() != compozyconfig.ProviderAuthModeBoundSecret ||
		(strings.TrimSpace(provider.AuthStatusCmd) == "" && !provider.VertexEnabled()) ||
		len(provider.EffectiveLaunchCredentialSlots()) == 0 ||
		m.providerSecrets == nil {
		return commandEnv, noop, nil
	}
	resolved := compozyconfig.ResolvedAgent{
		Provider:        name,
		ProfileName:     profileName,
		AuthMode:        provider.EffectiveAuthMode(),
		CredentialSlots: provider.CredentialSlots,
		Vertex:          provider.Vertex.Clone(),
	}
	bindings, err := m.injectProviderSecrets(ctx, resolved, commandEnv)
	if err != nil {
		return nil, noop, err
	}
	return bindings.env, func() {
		runProviderSecretRedactions(bindings.redactionCleanups)
	}, nil
}

func (m *Manager) classifyAutomaticProviderCandidate(
	ctx context.Context,
	preStarter *providers.PreStarter,
	name string,
	provider compozyconfig.ProviderConfig,
	probeEnv, launchProbeEnv *providers.ProbeEnv,
) automaticProviderReadiness {
	normalized := probeEnv.Normalize()
	launchNormalized := launchProbeEnv.Normalize()
	launchCLI, err := providers.LaunchCommandStatus(ctx, provider, &launchNormalized)
	if err != nil || (launchCLI != nil && launchCLI.Command != "" && !launchCLI.Present) {
		return automaticProviderNotReady
	}
	if provider.EffectiveAuthMode() == compozyconfig.ProviderAuthModeNone {
		return automaticProviderVerified
	}
	classifyEnv := &normalized
	if strings.TrimSpace(provider.AuthStatusCmd) == "" {
		classifyEnv = &launchNormalized
	}
	classification, err := providers.ClassifyDeclared(ctx, provider, classifyEnv)
	if err != nil {
		return automaticProviderNotReady
	}
	if classification.Code != "" && classification.State != providers.ProviderAuthStateUnknown {
		return automaticProviderNotReady
	}
	if provider.VertexEnabled() && classification.Unverified {
		return automaticProviderUnverified
	}
	if strings.TrimSpace(provider.AuthStatusCmd) != "" {
		probe := preStarter.PreStart(ctx, provider, probeEnv)
		if probe.Item != nil {
			return automaticProviderNotReady
		}
		return automaticProviderVerified
	}
	if classification.State == providers.ProviderAuthStateAuthenticated {
		return automaticProviderVerified
	}
	if classification.Unverified {
		if verdict, ok := m.providerAuthVerdicts.Lookup(name, provider, normalized.CommandEnv); ok {
			switch verdict.Classification.State {
			case providers.ProviderAuthStateAuthenticated:
				return automaticProviderVerified
			case providers.ProviderAuthStateNeedsLogin, providers.ProviderAuthStatePermissionDenied:
				return automaticProviderNotReady
			}
		}
		return automaticProviderUnverified
	}
	return automaticProviderNotReady
}

func automaticProviderCandidates(cfg *compozyconfig.Config) []string {
	builtins := compozyconfig.BuiltinProviders()
	seen := make(map[string]struct{}, len(builtins)+len(cfg.Providers))
	ordered := make([]string, 0, len(builtins)+len(cfg.Providers))
	add := func(name string) {
		canonical := compozyconfig.CanonicalProviderName(name)
		if canonical == "" || cfg.IsProviderDisabled(canonical) {
			return
		}
		if _, exists := seen[canonical]; exists {
			return
		}
		seen[canonical] = struct{}{}
		ordered = append(ordered, canonical)
	}
	for _, name := range automaticProviderPriority {
		if _, ok := builtins[name]; ok {
			add(name)
			continue
		}
		if _, ok := cfg.Providers[name]; ok {
			add(name)
		}
	}
	extras := make([]string, 0, len(cfg.Providers))
	for name := range cfg.Providers {
		if trimmed := strings.TrimSpace(name); trimmed != "" {
			extras = append(extras, trimmed)
		}
	}
	slices.Sort(extras)
	for _, name := range extras {
		add(name)
	}
	return ordered
}
