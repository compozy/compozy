package session

import (
	"context"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	authproviders "github.com/compozy/compozy/internal/providers"
)

// Pin references before affinity checks; rotating values or default ADC accounts remain outside declaration identity.
func (m *Manager) resolveVertexRouteIdentity(
	ctx context.Context,
	profile string,
	resolved compozyconfig.ResolvedAgent,
) (compozyconfig.ResolvedAgent, error) {
	resolved.ProfileName = strings.TrimSpace(profile)
	if !resolved.Vertex.EffectiveEnabled() {
		return resolved, nil
	}
	provider, err := authproviders.ProfileProviderConfig(
		ctx,
		resolved.Provider,
		resolved.ProfileName,
		providerConfigFromResolvedAgent(resolved),
		providerSecretMetadataResolver{resolver: m.providerSecrets},
	)
	if err != nil {
		return compozyconfig.ResolvedAgent{}, err
	}
	resolved.Vertex = provider.Vertex
	resolved.CredentialSlots = provider.CredentialSlots
	return resolved, nil
}

func (m *Manager) resolveFallbackVertexIdentity(
	ctx context.Context,
	profile string,
	route FallbackRoute,
) (FallbackRoute, error) {
	resolved, err := m.resolveVertexRouteIdentity(
		ctx,
		profile,
		compozyconfig.ResolvedAgent{Provider: route.Provider, Vertex: route.Vertex},
	)
	if err != nil {
		return FallbackRoute{}, err
	}
	route.Vertex = resolved.Vertex
	return route, nil
}
