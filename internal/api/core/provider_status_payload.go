package core

import (
	"context"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/diagnostics"
	observepkg "github.com/compozy/compozy/internal/observe"
)

func (h *BaseHandlers) providerStatusPayloads(
	ctx context.Context,
	health *observepkg.Health,
) ([]contract.ProviderStatusPayload, error) {
	cfg, err := h.profileProviderConfig(ctx, defaultProfileReadScope)
	if err != nil {
		return nil, err
	}
	entries, err := h.providerInventory(ctx, defaultProfileReadScope, &cfg)
	if err != nil {
		return nil, err
	}
	inUse := providersInUse(&cfg, health)
	payloads := make([]contract.ProviderStatusPayload, 0, len(entries))
	for i := range entries {
		provider := &entries[i].summary
		status := &provider.AuthStatus
		name := strings.TrimSpace(provider.Name)
		payload := contract.ProviderStatusPayload{
			Name:          name,
			DisplayName:   strings.TrimSpace(provider.DisplayName),
			Default:       provider.Default,
			Enabled:       provider.Enabled,
			InUse:         inUse[compozyconfig.CanonicalProviderName(name)],
			Unverified:    entries[i].unverified,
			Mode:          strings.TrimSpace(status.Mode),
			EnvPolicy:     strings.TrimSpace(status.EnvPolicy),
			HomePolicy:    strings.TrimSpace(status.HomePolicy),
			State:         strings.TrimSpace(status.State),
			Code:          strings.TrimSpace(status.Code),
			Message:       diagnostics.RedactAndBound(status.Message, maxDiagnosticPayloadBytes),
			StatusCommand: diagnostics.RedactAndBound(status.StatusCmd, maxDiagnosticPayloadBytes),
			Login:         status.Login,
		}
		if status.LastProbeAt != nil && !status.LastProbeAt.IsZero() {
			payload.LastProbeAt = new(status.LastProbeAt.UTC())
		}
		payloads = append(payloads, payload)
	}
	return payloads, nil
}

// providersInUse returns the providers that this installation depends on. A problem of any other
// provider is not a problem of the installation.
func providersInUse(cfg *compozyconfig.Config, health *observepkg.Health) map[string]bool {
	inUse := make(map[string]bool)
	use := func(provider string) {
		if name := compozyconfig.CanonicalProviderName(provider); name != "" {
			inUse[name] = true
		}
	}
	use(cfg.Defaults.Provider)
	for _, role := range []*compozyconfig.RoleConfig{
		&cfg.Roles.AutoTitle, &cfg.Roles.ActionReview, &cfg.Roles.Background,
	} {
		if !role.Enabled {
			continue
		}
		use(role.Provider)
		for i := range role.FallbackChain {
			use(role.FallbackChain[i].Provider)
		}
	}
	for i := range health.AgentProbes {
		// A probe without an agent only repeats a configured provider.
		if probe := &health.AgentProbes[i]; strings.TrimSpace(probe.AgentName) != "" {
			use(probe.Provider)
		}
	}
	for i := range health.RecentUse {
		use(health.RecentUse[i].Provider)
	}
	return inUse
}
