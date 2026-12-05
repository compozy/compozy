package session

import (
	"context"
	"slices"
	"strings"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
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
	"copilot",
	"opencode",
	"cursor",
	"kimi-cli",
	"qwen-code",
	"pi",
	"openrouter",
	"vercel-ai-gateway",
	"xai",
	"moonshot",
	"zai",
}

func (m *Manager) resolveAutomaticProvider(ctx context.Context, cfg *compozyconfig.Config) string {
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
	for _, name := range candidates {
		if ctx.Err() != nil {
			return ""
		}
		provider, err := cfg.ResolveProvider(name)
		if err != nil {
			continue
		}
		probeCtx, cancel := context.WithTimeout(ctx, automaticProviderProbeTimeout)
		probe := preStarter.PreStart(probeCtx, provider, &providers.ProbeEnv{
			ProviderName: name,
			HomePaths:    m.homePaths,
		})
		cancel()
		if probe.Item == nil {
			return name
		}
	}
	return ""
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
