package session

import (
	"context"
	"os"
	"slices"
	"strings"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/providerenv"
	"github.com/compozy/compozy/internal/providers"
)

const automaticProviderProbeTimeout = 5 * time.Second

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

func (m *Manager) resolveAutomaticProvider(
	ctx context.Context,
	cfg *compozyconfig.Config,
	profileName string,
	cwd string,
) string {
	if cfg == nil {
		return ""
	}
	if m.automaticProviderResolver != nil {
		return compozyconfig.CanonicalProviderName(m.automaticProviderResolver(ctx, cfg))
	}
	candidates := automaticProviderCandidates(cfg)
	if len(candidates) == 0 {
		return ""
	}
	preStarter := providers.NewPreStarter()
	baseEnv := os.Environ()
	for _, name := range candidates {
		if ctx.Err() != nil {
			return ""
		}
		if m.automaticProviderCandidateReady(ctx, preStarter, cfg, name, profileName, cwd, baseEnv) {
			return name
		}
	}
	return ""
}

func (m *Manager) automaticProviderCandidateReady(
	ctx context.Context,
	preStarter *providers.PreStarter,
	cfg *compozyconfig.Config,
	name string,
	profileName string,
	cwd string,
	baseEnv []string,
) bool {
	provider, err := cfg.ResolveProvider(name)
	if err != nil {
		return false
	}
	vault := providerSecretMetadataResolver{resolver: m.providerSecrets}
	if slots, slotErr := providers.ProfileCredentialSlots(
		ctx, name, profileName, provider.CredentialSlots, vault,
	); slotErr == nil {
		provider.CredentialSlots = slots
	}
	env := slices.Clone(baseEnv)
	if provider.HomePolicy == compozyconfig.ProviderHomePolicyIsolated {
		if isolated, homeErr := providerenv.ApplyHomePolicy(
			m.homePaths, name, provider.HomePolicy, env,
		); homeErr == nil {
			env = isolated
		}
	}
	if provider.Harness == compozyconfig.ProviderHarnessPiACP &&
		provider.AuthMode == compozyconfig.ProviderAuthModeNativeCLI {
		if piEnv, piErr := providerenv.ApplyPiAgentDirPolicy(
			m.homePaths, name, provider.HomePolicy, env,
		); piErr == nil {
			env = piEnv
		}
	}
	probeCtx, cancel := context.WithTimeout(ctx, automaticProviderProbeTimeout)
	defer cancel()
	probe := preStarter.PreStart(probeCtx, provider, &providers.ProbeEnv{
		ProviderName:   name,
		HomePaths:      m.homePaths,
		LookupEnv:      providerLookupEnv(env),
		Vault:          vault,
		CommandEnv:     env,
		CommandDir:     cwd,
		LookPath:       providerLookPath(env, cwd),
		ResolveCommand: providers.DefaultProviderAuthCommandResolver,
		RunCommand:     providers.DefaultProviderAuthCommandRunner,
	})
	return probe.Item == nil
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
