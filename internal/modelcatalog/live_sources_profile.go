package modelcatalog

import (
	"context"
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/vault"

	compozyconfig "github.com/compozy/compozy/internal/config"
	authproviders "github.com/compozy/compozy/internal/providers"
)

// ProfileNameResolver resolves durable ownership IDs to credential namespace names.
type ProfileNameResolver interface {
	ProfileName(context.Context, string) (string, error)
}

// PreflightUsesProfileCredentials reports whether a profile override can change this source's readiness.
func (s *LiveProviderSource) PreflightUsesProfileCredentials() bool {
	provider := s.providerSnapshot()
	for _, binding := range provider.VertexADCDeclarations() {
		if strings.HasPrefix(vault.NormalizeRef(binding.Ref), vault.ProfileSecretRefPrefix) {
			return true
		}
	}
	_, hasMetadata := s.secretResolver.(authproviders.VaultRefResolver)
	return hasMetadata && provider.VertexEnabled() && len(provider.EffectiveLaunchCredentialSlots()) > 0
}

func (s *LiveProviderSource) providerForScope(
	ctx context.Context,
	scope CatalogExecutionContext,
) (compozyconfig.ProviderConfig, error) {
	provider := s.providerSnapshot()
	metadata, ok := s.secretResolver.(authproviders.VaultRefResolver)
	if !ok || !provider.VertexEnabled() || scope.ProfileID == "" ||
		len(provider.EffectiveLaunchCredentialSlots()) == 0 {
		return provider, nil
	}
	if s.profileNames == nil {
		return compozyconfig.ProviderConfig{}, errors.New(
			"model catalog: profile name resolver is required for scoped Vertex credentials",
		)
	}
	name, err := s.profileNames.ProfileName(ctx, scope.ProfileID)
	if err != nil {
		return compozyconfig.ProviderConfig{}, err
	}
	return authproviders.ProfileProviderConfig(ctx, s.providerID, name, provider, metadata)
}

// ScopedCatalogExecutionFingerprint partitions Vertex observations by the actual profile binding.
func (s *LiveProviderSource) ScopedCatalogExecutionFingerprint(
	ctx context.Context,
	scope CatalogExecutionContext,
) (string, error) {
	provider, err := s.providerForScope(ctx, scope)
	if err != nil {
		return "", err
	}
	return s.executionFingerprint(provider)
}
