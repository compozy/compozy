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
	"claude",
	"codex",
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

func (m *Manager) resolveAutomaticProvider(
	ctx context.Context,
	cfg *compozyconfig.Config,
	profileName string,
	cwd string,
	commandOverride string,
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
	trimmedOverride := strings.TrimSpace(commandOverride)
	var unverifiedFallback string
	for _, name := range candidates {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		readiness := m.automaticProviderCandidateReadiness(
			ctx, preStarter, cfg, name, profileName, cwd, trimmedOverride, baseEnv,
		)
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
	profileName string,
	cwd string,
	commandOverride string,
	baseEnv []string,
) automaticProviderReadiness {
	provider, err := cfg.ResolveProvider(name)
	if err != nil {
		return automaticProviderNotReady
	}
	if commandOverride != "" {
		provider.Command = commandOverride
	}
	vault := providerSecretMetadataResolver{resolver: m.providerSecrets}
	slots, slotErr := providers.ProfileCredentialSlots(
		ctx, name, profileName, provider.CredentialSlots, vault,
	)
	if slotErr != nil {
		return automaticProviderNotReady
	}
	provider.CredentialSlots = slots
	commandEnv, envErr := providerauth.DiagnosticCommandEnv(m.homePaths, name, provider, baseEnv)
	if envErr != nil {
		return automaticProviderNotReady
	}
	probeCtx, cancel := context.WithTimeout(ctx, m.automaticProviderTimeout())
	defer cancel()
	commandEnv, cleanupSecrets, secretErr := m.prepareAutomaticProbeSecrets(
		probeCtx, name, profileName, provider, commandEnv,
	)
	if secretErr != nil {
		return automaticProviderNotReady
	}
	defer cleanupSecrets()

	probeEnv := &providers.ProbeEnv{
		ProviderName:   name,
		HomePaths:      m.homePaths,
		LookupEnv:      os.LookupEnv,
		Vault:          vault,
		CommandEnv:     commandEnv,
		CommandDir:     cwd,
		LookPath:       providerLookPath(commandEnv, cwd),
		ResolveCommand: providers.DefaultProviderAuthCommandResolver,
		RunCommand:     providers.DefaultProviderAuthCommandRunner,
	}
	return m.classifyAutomaticProviderCandidate(probeCtx, preStarter, name, provider, probeEnv)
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
		strings.TrimSpace(provider.AuthStatusCmd) == "" ||
		len(provider.CredentialSlots) == 0 ||
		m.providerSecrets == nil {
		return commandEnv, noop, nil
	}
	resolved := compozyconfig.ResolvedAgent{
		Provider:        name,
		ProfileName:     profileName,
		AuthMode:        provider.EffectiveAuthMode(),
		CredentialSlots: provider.CredentialSlots,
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
	probeEnv *providers.ProbeEnv,
) automaticProviderReadiness {
	normalized := probeEnv.Normalize()
	launchCLI, err := providers.LaunchCommandStatus(ctx, provider, &normalized)
	if err != nil || (launchCLI != nil && launchCLI.Command != "" && !launchCLI.Present) {
		return automaticProviderNotReady
	}
	if provider.EffectiveAuthMode() == compozyconfig.ProviderAuthModeNone {
		return automaticProviderVerified
	}
	classification, err := providers.ClassifyDeclared(ctx, provider, &normalized)
	if err != nil {
		return automaticProviderNotReady
	}
	if classification.Code != "" && classification.State != providers.ProviderAuthStateUnknown {
		return automaticProviderNotReady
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
