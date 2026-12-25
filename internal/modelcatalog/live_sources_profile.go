package modelcatalog

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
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
	cwd, err := s.discoveryDirectory(ctx, provider, scope)
	if err != nil {
		return "", err
	}
	return s.executionFingerprint(provider, cwd)
}

// Workspace-local ADC and Gemini policy files must match the directory used by the discovery process.
func (s *LiveProviderSource) discoveryDirectory(
	ctx context.Context, provider compozyconfig.ProviderConfig, scope CatalogExecutionContext,
) (string, error) {
	if !provider.VertexEnabled() || scope.WorkspaceID == "" {
		return s.workingDir, nil
	}
	if s.workspaceDir == nil {
		return "", errors.New("model catalog: workspace resolver is required for Vertex discovery")
	}
	dir, err := s.workspaceDir(ctx, scope.WorkspaceID)
	if err != nil {
		return "", fmt.Errorf("model catalog: resolve Vertex workspace: %w", err)
	}
	if !filepath.IsAbs(dir) {
		return "", errors.New("model catalog: Vertex workspace root must be absolute")
	}
	return filepath.Clean(dir), nil
}

// UsesWorkspaceDirectory reports whether a workspace can change discovery prerequisites.
func (s *LiveProviderSource) UsesWorkspaceDirectory() bool {
	return s != nil && s.providerSnapshot().VertexEnabled()
}

// A direct provider discovery override has no authority to receive Vertex credentials.
func discoveryCommandOverride(provider compozyconfig.ProviderConfig) string {
	if provider.VertexEnabled() {
		return ""
	}
	return strings.TrimSpace(provider.Models.Discovery.Command)
}

func prepareVertexSessionCommand(provider *compozyconfig.ProviderConfig) error {
	selectors := provider.VertexADCDeclarations()
	if len(selectors) == 0 || provider.Command == "" {
		return nil
	}
	command, err := selectors.LaunchCommand(provider.Command)
	if err != nil {
		return fmt.Errorf("model catalog: prepare Vertex discovery command: %w", err)
	}
	provider.Command = command
	return nil
}
